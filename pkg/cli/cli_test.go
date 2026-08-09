package cli

import (
	"bytes"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/team-poem/kleos/pkg/gitx"
)

func TestParseInitArgs(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantStore  string
		wantViewer string
		wantErr    string
	}{
		{name: "no flags"},
		{name: "values", args: []string{"--store", "file:///tmp/team", "--viewer", "http://127.0.0.1:4747"}, wantStore: "file:///tmp/team", wantViewer: "http://127.0.0.1:4747"},
		{name: "missing store", args: []string{"--store"}, wantErr: "missing value for --store"},
		{name: "store followed by flag", args: []string{"--store", "--viewer", "http://127.0.0.1:4747"}, wantErr: "missing value for --store"},
		{name: "missing viewer", args: []string{"--viewer"}, wantErr: "missing value for --viewer"},
		{name: "unknown flag", args: []string{"--stroe", "file:///tmp/team"}, wantErr: `unknown flag "--stroe"`},
		{name: "positional", args: []string{"file:///tmp/team"}, wantErr: `unexpected argument "file:///tmp/team"`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts, err := parseInitArgs(tt.args)
			assertErrorContains(t, err, tt.wantErr)
			if err != nil {
				return
			}
			if opts.storeURL != tt.wantStore || opts.viewerURL != tt.wantViewer {
				t.Fatalf("options = %#v, want store %q viewer %q", opts, tt.wantStore, tt.wantViewer)
			}
		})
	}
}

func TestParseServeArgs(t *testing.T) {
	tests := []struct {
		name         string
		args         []string
		wantPort     string
		wantStore    bool
		wantStoreURL string
		wantErr      string
	}{
		{name: "defaults", wantPort: "4747"},
		{name: "port and store url", args: []string{"--port", "4848", "--store", "file:///tmp/team"}, wantPort: "4848", wantStore: true, wantStoreURL: "file:///tmp/team"},
		{name: "bare store remains valid", args: []string{"--store", "--port", "4848"}, wantPort: "4848", wantStore: true},
		{name: "missing port", args: []string{"--port"}, wantErr: "missing value for --port"},
		{name: "port followed by flag", args: []string{"--port", "--store"}, wantErr: "missing value for --port"},
		{name: "invalid port", args: []string{"--port", "not-a-number"}, wantErr: "expected a number from 1 to 65535"},
		{name: "unknown flag", args: []string{"--listen", "4848"}, wantErr: `unknown flag "--listen"`},
		{name: "positional", args: []string{"4848"}, wantErr: `unexpected argument "4848"`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts, err := parseServeArgs(tt.args)
			assertErrorContains(t, err, tt.wantErr)
			if err != nil {
				return
			}
			if opts.port != tt.wantPort || opts.storeRequested != tt.wantStore || opts.storeURL != tt.wantStoreURL {
				t.Fatalf("options = %#v, want port %q store %t url %q", opts, tt.wantPort, tt.wantStore, tt.wantStoreURL)
			}
		})
	}
}

func TestParsePRCommentArgs(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantNumber string
		wantPost   bool
		wantViewer string
		wantErr    string
	}{
		{name: "number", args: []string{"12"}, wantNumber: "12"},
		{name: "flags", args: []string{"team-poem/kleos#12", "--post", "--viewer", "http://127.0.0.1:4848"}, wantNumber: "12", wantPost: true, wantViewer: "http://127.0.0.1:4848"},
		// The ref sitting after a value flag used to be read as that flag's value.
		{name: "ref after a value flag", args: []string{"--viewer", "http://127.0.0.1:4848", "159"}, wantNumber: "159", wantViewer: "http://127.0.0.1:4848"},
		{name: "missing ref", args: []string{"--post"}, wantErr: "usage: kleos pr-comment"},
		{name: "missing viewer", args: []string{"12", "--viewer"}, wantErr: "missing value for --viewer"},
		{name: "viewer followed by flag", args: []string{"12", "--viewer", "--post"}, wantErr: "missing value for --viewer"},
		{name: "unknown flag", args: []string{"12", "--publish"}, wantErr: `unknown flag "--publish"`},
		{name: "extra ref", args: []string{"12", "13"}, wantErr: `unexpected argument "13"`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts, err := parsePRCommentArgs(tt.args)
			assertErrorContains(t, err, tt.wantErr)
			if err != nil {
				return
			}
			if opts.ref.Number != tt.wantNumber || opts.post != tt.wantPost || opts.viewerURL != tt.wantViewer {
				t.Fatalf("options = %#v, want number %q post %t viewer %q", opts, tt.wantNumber, tt.wantPost, tt.wantViewer)
			}
		})
	}
}

func TestRunInitValidatesBeforeSideEffects(t *testing.T) {
	root := filepath.Join(t.TempDir(), "archive")
	hookCalled := false
	err := runInitWith([]string{"--store"}, root, &bytes.Buffer{}, func(string) gitx.HookResult {
		hookCalled = true
		return gitx.HookInstalled
	})
	if err == nil || !strings.Contains(err.Error(), "missing value for --store") {
		t.Fatalf("error = %v", err)
	}
	if hookCalled {
		t.Fatal("git hook installer called for invalid arguments")
	}
	if _, statErr := os.Stat(root); !os.IsNotExist(statErr) {
		t.Fatalf("archive root was touched before validation: %v", statErr)
	}
}

func TestRunInitUsesSyntheticRootAndInjectedOutput(t *testing.T) {
	root := filepath.Join(t.TempDir(), "archive")
	var stdout bytes.Buffer
	hookCalled := false
	if err := runInitWith(nil, root, &stdout, func(string) gitx.HookResult {
		hookCalled = true
		return gitx.HookInstalled
	}); err != nil {
		t.Fatal(err)
	}
	if !hookCalled {
		t.Fatal("git hook installer was not called")
	}
	if _, err := os.Stat(filepath.Join(root, "sessions")); err != nil {
		t.Fatalf("synthetic archive was not created: %v", err)
	}
	if got := stdout.String(); !strings.Contains(got, "archive ready at "+root) || !strings.Contains(got, "git hook installed") {
		t.Fatalf("stdout = %q", got)
	}
}

func TestRunServeValidatesBeforeListener(t *testing.T) {
	listenerCalled := false
	err := runServeWith([]string{"--port"}, &bytes.Buffer{}, func(string, http.Handler) error {
		listenerCalled = true
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "missing value for --port") {
		t.Fatalf("error = %v", err)
	}
	if listenerCalled {
		t.Fatal("listener called for invalid arguments")
	}
}

func TestRunServeUsesInjectedListenerAndOutput(t *testing.T) {
	wantErr := errors.New("synthetic listener stop")
	var stdout bytes.Buffer
	err := runServeWith([]string{"--port", "4848"}, &stdout, func(addr string, handler http.Handler) error {
		if addr != "127.0.0.1:4848" {
			t.Fatalf("address = %q", addr)
		}
		if handler == nil {
			t.Fatal("handler is nil")
		}
		return wantErr
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("error = %v, want %v", err, wantErr)
	}
	if got := stdout.String(); !strings.Contains(got, "http://127.0.0.1:4848") || !strings.Contains(got, "deep links") {
		t.Fatalf("stdout = %q", got)
	}
}

func TestRunPRCommentValidatesBeforeArchiveRead(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	err := runPRComment([]string{"12", "--viewer"})
	if err == nil || !strings.Contains(err.Error(), "missing value for --viewer") {
		t.Fatalf("error = %v", err)
	}
}

func assertErrorContains(t *testing.T, err error, want string) {
	t.Helper()
	if want == "" {
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		return
	}
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("error = %v, want substring %q", err, want)
	}
}

// The pull request is a positional argument sitting among flags, one of which
// takes a value. Reading the flag's value as the pull request is the failure
// this pins down.
func TestPositionalArgSkipsFlagsAndTheirValues(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"bare", []string{"159"}, "159"},
		{"after a boolean flag", []string{"--post", "159"}, "159"},
		{"after a flag with a value", []string{"--viewer", "https://kleos.internal", "159"}, "159"},
		{"before a flag with a value", []string{"159", "--viewer", "https://kleos.internal"}, "159"},
		{"flags only", []string{"--post"}, ""},
		{"value flag with nothing after it", []string{"--viewer"}, ""},
		{"nothing", nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := positionalArg(tc.args, "--viewer"); got != tc.want {
				t.Errorf("positionalArg(%q) = %q, want %q", tc.args, got, tc.want)
			}
		})
	}
}
