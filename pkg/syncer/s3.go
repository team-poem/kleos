// S3-compatible implementation of the Store port (spec 6-3). Signing is
// SigV4 written against the standard library: adding an AWS SDK would pull a
// dependency tree into a tool whose whole point is being auditable.
package syncer

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	signAlgorithm = "AWS4-HMAC-SHA256"
	s3Service     = "s3"
	defaultRegion = "us-east-1"
)

type credentials struct {
	AccessKeyID     string
	SecretAccessKey string
	SessionToken    string
}

// resolveCredentials reads the environment first, then the shared credentials
// file. Static keys only — the SSO/role providers belong to the SDK we are
// deliberately not taking.
func resolveCredentials() (credentials, error) {
	c := credentials{
		AccessKeyID:     os.Getenv("AWS_ACCESS_KEY_ID"),
		SecretAccessKey: os.Getenv("AWS_SECRET_ACCESS_KEY"),
		SessionToken:    os.Getenv("AWS_SESSION_TOKEN"),
	}
	if c.AccessKeyID != "" && c.SecretAccessKey != "" {
		return c, nil
	}
	if fileCreds, ok := credentialsFromFile(); ok {
		return fileCreds, nil
	}
	return credentials{}, fmt.Errorf("no AWS credentials — set AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY, or add a profile to ~/.aws/credentials")
}

func credentialsFromFile() (credentials, bool) {
	sharedPath := os.Getenv("AWS_SHARED_CREDENTIALS_FILE")
	if sharedPath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return credentials{}, false
		}
		sharedPath = filepath.Join(home, ".aws", "credentials")
	}
	data, err := os.ReadFile(sharedPath)
	if err != nil {
		return credentials{}, false
	}
	profile := os.Getenv("AWS_PROFILE")
	if profile == "" {
		profile = "default"
	}
	var c credentials
	inProfile := false
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			inProfile = strings.TrimSpace(line[1:len(line)-1]) == profile
			continue
		}
		if !inProfile {
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if !found {
			continue
		}
		switch strings.TrimSpace(key) {
		case "aws_access_key_id":
			c.AccessKeyID = strings.TrimSpace(value)
		case "aws_secret_access_key":
			c.SecretAccessKey = strings.TrimSpace(value)
		case "aws_session_token":
			c.SessionToken = strings.TrimSpace(value)
		}
	}
	return c, c.AccessKeyID != "" && c.SecretAccessKey != ""
}

type s3Store struct {
	bucket    string
	prefix    string
	region    string
	endpoint  *url.URL // nil means real AWS
	pathStyle bool
	creds     credentials
	client    *http.Client
	now       func() time.Time
}

// newS3Store parses s3://<bucket>/<prefix>[?region=&endpoint=&pathStyle=].
// The endpoint parameter is what makes this "S3-compatible" rather than
// "AWS only": MinIO, R2 and Ceph all speak the same signed requests.
func newS3Store(storeURL string) (*s3Store, error) {
	parsed, err := url.Parse(storeURL)
	if err != nil {
		return nil, fmt.Errorf("bad store url %q: %w", storeURL, err)
	}
	if parsed.Host == "" {
		return nil, fmt.Errorf("bad store url %q — expected s3://<bucket>[/<prefix>]", storeURL)
	}
	query := parsed.Query()
	store := &s3Store{
		bucket: parsed.Host,
		prefix: strings.Trim(parsed.Path, "/"),
		region: firstNonEmpty(query.Get("region"), os.Getenv("AWS_REGION"), os.Getenv("AWS_DEFAULT_REGION"), defaultRegion),
		client: &http.Client{Timeout: 60 * time.Second},
		now:    time.Now,
	}
	if raw := query.Get("endpoint"); raw != "" {
		endpoint, err := url.Parse(raw)
		if err != nil || endpoint.Host == "" {
			return nil, fmt.Errorf("bad endpoint %q in store url — expected https://host[:port]", raw)
		}
		store.endpoint = endpoint
		store.pathStyle = true // self-hosted stores rarely have wildcard DNS
	}
	if raw := query.Get("pathStyle"); raw != "" {
		store.pathStyle = raw == "true" || raw == "1"
	}
	creds, err := resolveCredentials()
	if err != nil {
		return nil, err
	}
	store.creds = creds
	return store, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func (s *s3Store) Upload(relPath, sourcePath string) error {
	data, err := os.ReadFile(sourcePath)
	if err != nil {
		return err
	}
	return s.UploadData(relPath, data)
}

func (s *s3Store) UploadData(relPath string, data []byte) error {
	key := s.key(relPath)
	response, err := s.do(http.MethodPut, key, nil, data)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return storeError("upload "+key, response)
	}
	_, _ = io.Copy(io.Discard, response.Body)
	return nil
}

func (s *s3Store) Get(relPath string) ([]byte, error) {
	key := s.key(relPath)
	response, err := s.do(http.MethodGet, key, nil, nil)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("%s: %w", relPath, ErrNotFound)
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return nil, storeError("get "+key, response)
	}
	return io.ReadAll(response.Body)
}

// listObjectsResult is the ListObjectsV2 response, kept to the fields we act
// on — the rest of the document passes by untouched.
type listObjectsResult struct {
	Contents []struct {
		Key string `xml:"Key"`
	} `xml:"Contents"`
	IsTruncated           bool   `xml:"IsTruncated"`
	NextContinuationToken string `xml:"NextContinuationToken"`
}

// List pages through ListObjectsV2 and returns store-relative keys, so
// callers never see the bucket prefix.
func (s *s3Store) List(prefix string) ([]string, error) {
	var keys []string
	token := ""
	for page := 0; page < maxListPages; page++ {
		query := url.Values{"list-type": {"2"}, "prefix": {s.key(prefix)}, "max-keys": {"1000"}}
		if token != "" {
			query.Set("continuation-token", token)
		}
		response, err := s.do(http.MethodGet, "", query, nil)
		if err != nil {
			return nil, err
		}
		body, readErr := io.ReadAll(response.Body)
		response.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		if response.StatusCode < 200 || response.StatusCode > 299 {
			return nil, fmt.Errorf("list %s: store returned %s %s", prefix, response.Status, oneLine(string(body)))
		}
		var result listObjectsResult
		if err := xml.Unmarshal(body, &result); err != nil {
			return nil, fmt.Errorf("list %s: unreadable response from the store: %w", prefix, err)
		}
		for _, object := range result.Contents {
			keys = append(keys, s.relative(object.Key))
		}
		if !result.IsTruncated || result.NextContinuationToken == "" {
			break
		}
		token = result.NextContinuationToken
	}
	sort.Strings(keys)
	return keys, nil
}

const maxListPages = 1000 // a bucket that never stops paging is a bug, not a big bucket

func (s *s3Store) key(relPath string) string {
	key := strings.TrimPrefix(relPath, "/")
	if s.prefix != "" {
		key = s.prefix + "/" + key
	}
	return key
}

func (s *s3Store) relative(key string) string {
	if s.prefix == "" {
		return key
	}
	return strings.TrimPrefix(strings.TrimPrefix(key, s.prefix), "/")
}

// do signs and sends one request. The body is held in memory because SigV4
// needs its hash before the first byte goes out.
func (s *s3Store) do(method, key string, query url.Values, body []byte) (*http.Response, error) {
	endpoint, host := s.requestURL(key)
	if len(query) > 0 {
		endpoint += "?" + encodeQuery(query)
	}
	request, err := http.NewRequest(method, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.Host = host
	request.ContentLength = int64(len(body))
	if method == http.MethodPut {
		request.Header.Set("Content-Type", contentType(key))
	}
	payloadHash := hexSHA256(body)
	request.Header.Set("X-Amz-Content-Sha256", payloadHash)
	signV4(request, payloadHash, s.creds, s.region, s3Service, s.now())
	response, err := s.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", strings.ToLower(method), key, err)
	}
	return response, nil
}

func storeError(what string, response *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(response.Body, 512))
	return fmt.Errorf("%s: store returned %s %s", what, response.Status, oneLine(string(body)))
}

// requestURL returns the absolute URL and the Host header to sign. Virtual
// host style is the AWS default; path style is used for custom endpoints.
func (s *s3Store) requestURL(key string) (string, string) {
	scheme, host := "https", s.bucket+".s3."+s.region+".amazonaws.com"
	basePath := ""
	if s.endpoint != nil {
		scheme, host = s.endpoint.Scheme, s.endpoint.Host
		basePath = strings.TrimSuffix(s.endpoint.Path, "/")
		if !s.pathStyle {
			host = s.bucket + "." + host
		}
	}
	if s.pathStyle {
		basePath += "/" + s.bucket
	}
	return scheme + "://" + host + basePath + escapePath(key), host
}

func contentType(relPath string) string {
	switch path.Ext(relPath) {
	case ".jsonl":
		return "application/x-ndjson"
	case ".json":
		return "application/json"
	default:
		return "application/octet-stream"
	}
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// signV4 signs the request in place with AWS Signature Version 4. Every
// header already on the request is signed, so callers control the signed set
// by setting headers before calling.
func signV4(request *http.Request, payloadHash string, creds credentials, region, service string, at time.Time) {
	amzDate := at.UTC().Format("20060102T150405Z")
	dateStamp := at.UTC().Format("20060102")
	request.Header.Set("X-Amz-Date", amzDate)
	if creds.SessionToken != "" {
		request.Header.Set("X-Amz-Security-Token", creds.SessionToken)
	}

	host := request.Host
	if host == "" {
		host = request.URL.Host
	}
	names := []string{"host"}
	values := map[string]string{"host": host}
	for name, headerValues := range request.Header {
		lower := strings.ToLower(name)
		if lower == "authorization" || lower == "content-length" || lower == "user-agent" {
			continue
		}
		names = append(names, lower)
		values[lower] = strings.TrimSpace(strings.Join(headerValues, ","))
	}
	sort.Strings(names)
	var canonicalHeaders strings.Builder
	for _, name := range names {
		canonicalHeaders.WriteString(name + ":" + values[name] + "\n")
	}
	signedHeaders := strings.Join(names, ";")

	canonicalRequest := strings.Join([]string{
		request.Method,
		canonicalURI(request.URL),
		canonicalQuery(request.URL),
		canonicalHeaders.String(),
		signedHeaders,
		payloadHash,
	}, "\n")

	scope := dateStamp + "/" + region + "/" + service + "/aws4_request"
	stringToSign := strings.Join([]string{
		signAlgorithm,
		amzDate,
		scope,
		hexSHA256([]byte(canonicalRequest)),
	}, "\n")

	key := hmacSHA256([]byte("AWS4"+creds.SecretAccessKey), dateStamp)
	key = hmacSHA256(key, region)
	key = hmacSHA256(key, service)
	key = hmacSHA256(key, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(key, stringToSign))

	request.Header.Set("Authorization", fmt.Sprintf("%s Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		signAlgorithm, creds.AccessKeyID, scope, signedHeaders, signature))
}

// canonicalURI uses the already-escaped path: the request URL was built with
// escapePath, so escaping it again would double-encode the percent signs.
func canonicalURI(u *url.URL) string {
	escaped := u.EscapedPath()
	if escaped == "" {
		return "/"
	}
	return escaped
}

func canonicalQuery(u *url.URL) string { return encodeQuery(u.Query()) }

// encodeQuery is also what builds the query actually sent, rather than
// url.Values.Encode: Encode writes a space as '+' while SigV4 canonicalises
// it as %20, and a request whose wire form disagrees with what was signed is
// rejected.
func encodeQuery(query url.Values) string {
	keys := make([]string, 0, len(query))
	for key := range query {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		values := append([]string(nil), query[key]...)
		sort.Strings(values)
		for _, value := range values {
			parts = append(parts, escapeSegment(key)+"="+escapeSegment(value))
		}
	}
	return strings.Join(parts, "&")
}

// escapePath encodes each segment per RFC 3986 and keeps the separators. S3
// signs the path encoded exactly once.
func escapePath(p string) string {
	segments := strings.Split(p, "/")
	for i, segment := range segments {
		segments[i] = escapeSegment(segment)
	}
	return "/" + strings.TrimPrefix(strings.Join(segments, "/"), "/")
}

func escapeSegment(s string) string {
	var out strings.Builder
	for _, b := range []byte(s) {
		switch {
		case b >= 'A' && b <= 'Z', b >= 'a' && b <= 'z', b >= '0' && b <= '9',
			b == '-', b == '_', b == '.', b == '~':
			out.WriteByte(b)
		default:
			fmt.Fprintf(&out, "%%%02X", b)
		}
	}
	return out.String()
}

func hexSHA256(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(data))
	return mac.Sum(nil)
}
