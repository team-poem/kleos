package syncer

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
)

func staticCreds(t *testing.T) {
	t.Helper()
	t.Setenv("AWS_ACCESS_KEY_ID", "AKIDEXAMPLE")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY")
	t.Setenv("AWS_SESSION_TOKEN", "")
	t.Setenv("AWS_REGION", "")
	t.Setenv("AWS_DEFAULT_REGION", "")
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(t.TempDir(), "absent"))
}

// The canonical AWS SigV4 test-suite case "get-vanilla": a fixed request whose
// published signature pins our signer to the spec rather than to itself.
func TestSignV4MatchesAWSTestVector(t *testing.T) {
	request, err := http.NewRequest(http.MethodGet, "https://example.amazonaws.com/", nil)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2015, 8, 30, 12, 36, 0, 0, time.UTC)
	creds := credentials{AccessKeyID: "AKIDEXAMPLE", SecretAccessKey: "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY"}
	signV4(request, hexSHA256(nil), creds, "us-east-1", "service", at)

	want := "AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/20150830/us-east-1/service/aws4_request, " +
		"SignedHeaders=host;x-amz-date, " +
		"Signature=5fa00fa31553b73ebf1942676e86291e8372ff2a2260956d9b8aae1d763fbf31"
	if got := request.Header.Get("Authorization"); got != want {
		t.Errorf("Authorization\n got: %s\nwant: %s", got, want)
	}
}

func TestSignV4SignsSessionTokenWhenPresent(t *testing.T) {
	request, _ := http.NewRequest(http.MethodPut, "https://bucket.s3.us-east-1.amazonaws.com/a/b.json", nil)
	request.Header.Set("X-Amz-Content-Sha256", hexSHA256(nil))
	creds := credentials{AccessKeyID: "AK", SecretAccessKey: "SK", SessionToken: "TOKEN"}
	signV4(request, hexSHA256(nil), creds, "us-east-1", s3Service, time.Unix(0, 0))

	if request.Header.Get("X-Amz-Security-Token") != "TOKEN" {
		t.Error("session token header not set")
	}
	if !strings.Contains(request.Header.Get("Authorization"), "host;x-amz-content-sha256;x-amz-date;x-amz-security-token") {
		t.Errorf("session token not signed: %s", request.Header.Get("Authorization"))
	}
}

func TestEscapePathEncodesPerRFC3986(t *testing.T) {
	cases := map[string]string{
		"sessions/a b/c.json": "/sessions/a%20b/c.json",
		"sessions/x~y-z_1.0":  "/sessions/x~y-z_1.0",
		"a+b/c%d":             "/a%2Bb/c%25d",
	}
	for in, want := range cases {
		if got := escapePath(in); got != want {
			t.Errorf("escapePath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNewS3StoreParsesURL(t *testing.T) {
	staticCreds(t)
	cases := []struct {
		name    string
		url     string
		wantURL string
	}{
		{
			name:    "virtual host style on aws",
			url:     "s3://team-archive/kleos?region=ap-northeast-2",
			wantURL: "https://team-archive.s3.ap-northeast-2.amazonaws.com/kleos/sessions/s1/manifest.json",
		},
		{
			name:    "custom endpoint defaults to path style",
			url:     "s3://team-archive?endpoint=https://minio.internal:9000",
			wantURL: "https://minio.internal:9000/team-archive/sessions/s1/manifest.json",
		},
		{
			name:    "custom endpoint with virtual host style",
			url:     "s3://team-archive?endpoint=https://minio.internal:9000&pathStyle=false",
			wantURL: "https://team-archive.minio.internal:9000/sessions/s1/manifest.json",
		},
		{
			name:    "path style can be forced on aws",
			url:     "s3://team-archive/kleos?pathStyle=true",
			wantURL: "https://team-archive.s3.us-east-1.amazonaws.com/team-archive/kleos/sessions/s1/manifest.json",
		},
	}
	for _, c := range cases {
		store, err := newS3Store(c.url)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		key := store.prefix
		if key != "" {
			key += "/"
		}
		got, _ := store.requestURL(key + "sessions/s1/manifest.json")
		if got != c.wantURL {
			t.Errorf("%s:\n got: %s\nwant: %s", c.name, got, c.wantURL)
		}
	}
}

func TestNewS3StoreFailsWithoutCredentials(t *testing.T) {
	t.Setenv("AWS_ACCESS_KEY_ID", "")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "")
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(t.TempDir(), "absent"))
	if _, err := NewStore("s3://team-archive"); err == nil {
		t.Fatal("expected an error when no credentials are resolvable")
	}
}

type capturedRequest struct {
	method  string
	path    string
	headers http.Header
	body    string
}

func s3TestServer(t *testing.T, status int) (*httptest.Server, *[]capturedRequest) {
	t.Helper()
	var got []capturedRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, capturedRequest{r.Method, r.URL.Path, r.Header.Clone(), string(body)})
		if status >= 400 {
			w.WriteHeader(status)
			_, _ = w.Write([]byte("<Error><Code>AccessDenied</Code></Error>"))
			return
		}
		w.WriteHeader(status)
	}))
	t.Cleanup(server.Close)
	return server, &got
}

func TestS3StoreUploadsSignedObject(t *testing.T) {
	staticCreds(t)
	server, captured := s3TestServer(t, http.StatusOK)
	store, err := newS3Store("s3://team-archive/kleos?endpoint=" + server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UploadData("sessions/s1/manifest.json", []byte(`{"schemaVersion":1}`)); err != nil {
		t.Fatal(err)
	}
	if len(*captured) != 1 {
		t.Fatalf("got %d requests, want 1", len(*captured))
	}
	request := (*captured)[0]
	if request.method != http.MethodPut {
		t.Errorf("method = %s, want PUT", request.method)
	}
	if request.path != "/team-archive/kleos/sessions/s1/manifest.json" {
		t.Errorf("path = %s", request.path)
	}
	if request.body != `{"schemaVersion":1}` {
		t.Errorf("body = %s", request.body)
	}
	if got := request.headers.Get("X-Amz-Content-Sha256"); got != hexSHA256([]byte(request.body)) {
		t.Errorf("payload hash header = %s", got)
	}
	if got := request.headers.Get("Content-Type"); got != "application/json" {
		t.Errorf("content type = %s", got)
	}
	auth := request.headers.Get("Authorization")
	if !strings.HasPrefix(auth, "AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/") ||
		!strings.Contains(auth, "host;x-amz-content-sha256;x-amz-date") {
		t.Errorf("authorization = %s", auth)
	}
}

func TestS3StoreUploadsFileWithNDJSONType(t *testing.T) {
	staticCreds(t)
	server, captured := s3TestServer(t, http.StatusOK)
	store, err := newS3Store("s3://team-archive?endpoint=" + server.URL)
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "redacted.jsonl")
	if err := os.WriteFile(source, []byte("{\"type\":\"user\"}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := store.Upload("sessions/s1/redacted.jsonl", source); err != nil {
		t.Fatal(err)
	}
	request := (*captured)[0]
	if request.path != "/team-archive/sessions/s1/redacted.jsonl" {
		t.Errorf("path = %s", request.path)
	}
	if request.body != "{\"type\":\"user\"}\n" {
		t.Errorf("body = %q", request.body)
	}
	if got := request.headers.Get("Content-Type"); got != "application/x-ndjson" {
		t.Errorf("content type = %s", got)
	}
}

func TestS3StoreReportsStoreErrors(t *testing.T) {
	staticCreds(t)
	server, _ := s3TestServer(t, http.StatusForbidden)
	store, err := newS3Store("s3://team-archive?endpoint=" + server.URL)
	if err != nil {
		t.Fatal(err)
	}
	err = store.UploadData("sessions/s1/manifest.json", []byte("{}"))
	if err == nil {
		t.Fatal("expected an error on 403")
	}
	if !strings.Contains(err.Error(), "403") || !strings.Contains(err.Error(), "AccessDenied") {
		t.Errorf("unhelpful error: %v", err)
	}
}

// Sync must stop at the first failed upload: a half-uploaded session set is
// still fail-closed behaviour, but silently reporting success is not.
func TestRunSurfacesStoreFailure(t *testing.T) {
	staticCreds(t)
	server, _ := s3TestServer(t, http.StatusInternalServerError)
	store, err := newS3Store("s3://team-archive?endpoint=" + server.URL)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	dir := filepath.Join(root, "sessions", "s1")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeManifest(t, dir, okManifest())
	if err := os.WriteFile(filepath.Join(dir, "redacted.jsonl"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stats, err := Run(store, root, t.TempDir(), false)
	if err == nil {
		t.Fatal("expected the store failure to propagate")
	}
	if stats.Uploaded != 0 {
		t.Errorf("uploaded = %d, want 0", stats.Uploaded)
	}
}

func TestCredentialsFromSharedFile(t *testing.T) {
	t.Setenv("AWS_ACCESS_KEY_ID", "")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "")
	t.Setenv("AWS_PROFILE", "team")
	path := filepath.Join(t.TempDir(), "credentials")
	body := "[default]\naws_access_key_id = WRONG\naws_secret_access_key = WRONG\n\n" +
		"; team store\n[team]\naws_access_key_id = AKIDTEAM\naws_secret_access_key = SECRETTEAM\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", path)

	creds, err := resolveCredentials()
	if err != nil {
		t.Fatal(err)
	}
	if creds.AccessKeyID != "AKIDTEAM" || creds.SecretAccessKey != "SECRETTEAM" {
		t.Errorf("got %+v, want the team profile", creds)
	}
}

// objectStoreServer is a minimal S3-compatible responder: enough of
// GetObject and ListObjectsV2 to exercise the read half of the port.
func objectStoreServer(t *testing.T, objects map[string]string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.URL.Query().Get("list-type") == "2" {
			writeListing(w, objects, r.URL.Query())
			return
		}
		body, ok := objects[strings.TrimPrefix(r.URL.Path, "/team-archive/")]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("<Error><Code>NoSuchKey</Code></Error>"))
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return server
}

// writeListing pages one key at a time so the continuation-token path is
// exercised by every listing of more than one object.
func writeListing(w http.ResponseWriter, objects map[string]string, query url.Values) {
	var keys []string
	for key := range objects {
		if strings.HasPrefix(key, query.Get("prefix")) {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	start := 0
	if token := query.Get("continuation-token"); token != "" {
		start = sort.SearchStrings(keys, token)
	}
	var body strings.Builder
	body.WriteString(`<?xml version="1.0"?><ListBucketResult>`)
	if start < len(keys) {
		fmt.Fprintf(&body, "<Contents><Key>%s</Key><Size>1</Size></Contents>", keys[start])
	}
	if start+1 < len(keys) {
		fmt.Fprintf(&body, "<IsTruncated>true</IsTruncated><NextContinuationToken>%s</NextContinuationToken>", keys[start+1])
	} else {
		body.WriteString("<IsTruncated>false</IsTruncated>")
	}
	body.WriteString(`</ListBucketResult>`)
	w.Header().Set("Content-Type", "application/xml")
	_, _ = w.Write([]byte(body.String()))
}

func TestS3StoreGetsObjects(t *testing.T) {
	staticCreds(t)
	server := objectStoreServer(t, map[string]string{
		"kleos/sessions/s1/manifest.json": `{"title":"a shared session"}`,
	})
	store, err := newS3Store("s3://team-archive/kleos?endpoint=" + server.URL)
	if err != nil {
		t.Fatal(err)
	}
	data, err := store.Get("sessions/s1/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{"title":"a shared session"}` {
		t.Errorf("body = %s", data)
	}
	if _, err := store.Get("sessions/gone/manifest.json"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing object err = %v, want ErrNotFound", err)
	}
}

func TestS3StoreListsEveryPageAndStripsThePrefix(t *testing.T) {
	staticCreds(t)
	objects := map[string]string{
		"kleos/sessions/s1/manifest.json":  "{}",
		"kleos/sessions/s1/redacted.jsonl": "{}",
		"kleos/sessions/s2/manifest.json":  "{}",
		"kleos/notes.txt":                  "ignored by prefix",
	}
	server := objectStoreServer(t, objects)
	store, err := newS3Store("s3://team-archive/kleos?endpoint=" + server.URL)
	if err != nil {
		t.Fatal(err)
	}
	keys, err := store.List("sessions/")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"sessions/s1/manifest.json",
		"sessions/s1/redacted.jsonl",
		"sessions/s2/manifest.json",
	}
	if !slices.Equal(keys, want) {
		t.Errorf("list = %v, want %v", keys, want)
	}
}

// The query goes on the wire in the same encoding it was signed in. A
// continuation token is opaque, so it can carry bytes url.Values.Encode would
// have written differently ('+' for a space) and broken the signature over.
func TestEncodeQueryMatchesTheCanonicalForm(t *testing.T) {
	query := url.Values{
		"list-type":          {"2"},
		"continuation-token": {"page two/next+token"},
	}
	encoded := encodeQuery(query)
	if strings.Contains(encoded, "+") {
		t.Errorf("query encodes a space as '+': %s", encoded)
	}
	if !strings.Contains(encoded, "page%20two%2Fnext%2Btoken") {
		t.Errorf("token not escaped per RFC 3986: %s", encoded)
	}
	parsed, err := url.Parse("https://example.com/?" + encoded)
	if err != nil {
		t.Fatal(err)
	}
	if got := canonicalQuery(parsed); got != encoded {
		t.Errorf("signed query %q does not match the sent query %q", got, encoded)
	}
}

func TestS3StoreRoundTripsThroughTheStore(t *testing.T) {
	staticCreds(t)
	objects := map[string]string{}
	server := objectStoreServer(t, objects)
	store, err := newS3Store("s3://team-archive?endpoint=" + server.URL)
	if err != nil {
		t.Fatal(err)
	}
	// The fake keeps uploads out of its map, so a round trip is only possible
	// through what List/Get report: seed the object, then read it back.
	objects["sessions/s1/redacted.jsonl"] = "{\"type\":\"user\"}\n"
	keys, err := store.List("sessions/")
	if err != nil || !slices.Equal(keys, []string{"sessions/s1/redacted.jsonl"}) {
		t.Fatalf("list = %v, %v", keys, err)
	}
	data, err := store.Get(keys[0])
	if err != nil || string(data) != "{\"type\":\"user\"}\n" {
		t.Fatalf("get = %q, %v", data, err)
	}
}
