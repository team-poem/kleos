package syncer

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
