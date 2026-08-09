package syncer

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/team-poem/kleos/pkg/manifest"
	"github.com/team-poem/kleos/pkg/redact"
)

func okManifest() *manifest.Manifest {
	v := redact.RulesVersion
	return &manifest.Manifest{Redaction: manifest.Redaction{Applied: true, RulesVersion: &v, Hits: 1}}
}

func TestEligibleIsFailClosed(t *testing.T) {
	stale := redact.RulesVersion - 1
	cases := []struct {
		name  string
		m     *manifest.Manifest
		facts FileFacts
		want  bool
	}{
		{"no redacted copy", okManifest(), FileFacts{RedactedExists: false}, false},
		{"not applied", &manifest.Manifest{}, FileFacts{RedactedExists: true}, false},
		{"stale rules", &manifest.Manifest{Redaction: manifest.Redaction{Applied: true, RulesVersion: &stale}},
			FileFacts{RedactedExists: true}, false},
		{"stale mtime", okManifest(), FileFacts{RedactedExists: true, RedactedMtimeMs: 100, SourceMtimeMs: 200}, false},
		{"ok", okManifest(), FileFacts{RedactedExists: true, RedactedMtimeMs: 300, SourceMtimeMs: 200}, true},
	}
	for _, c := range cases {
		if got := Eligible(c.m, c.facts); got.OK != c.want {
			t.Errorf("%s: got %+v, want ok=%v", c.name, got, c.want)
		}
	}
}

func writeManifest(t *testing.T, dir string, m *manifest.Manifest) {
	t.Helper()
	shared, err := SharedManifest(m, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), shared, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRunUploadsOnlyRedactedAndManifest(t *testing.T) {
	tmp := t.TempDir()
	archiveRoot := filepath.Join(tmp, "archive")
	storeRoot := filepath.Join(tmp, "store")

	eligible := filepath.Join(archiveRoot, "sessions", "s-ok")
	writeManifest(t, eligible, okManifest())
	os.WriteFile(filepath.Join(eligible, "redacted.jsonl"), []byte("{\"type\":\"user\"}\n"), 0o644)
	os.WriteFile(filepath.Join(eligible, "transcript.jsonl"), []byte("ORIGINAL - MUST NOT LEAVE\n"), 0o644)

	raw := filepath.Join(archiveRoot, "sessions", "s-raw")
	writeManifest(t, raw, &manifest.Manifest{})

	store, err := NewStore("file://" + storeRoot)
	if err != nil {
		t.Fatal(err)
	}
	stats, err := Run(store, archiveRoot, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Uploaded != 1 || len(stats.Skipped) != 1 || stats.Skipped[0].Reason != "no redacted copy" {
		t.Fatalf("stats = %+v", stats)
	}
	if _, err := os.Stat(filepath.Join(storeRoot, "sessions", "s-ok", "transcript.jsonl")); err == nil {
		t.Fatal("original transcript leaked into the store")
	}
	if _, err := os.Stat(filepath.Join(storeRoot, "sessions", "s-ok", "redacted.jsonl")); err != nil {
		t.Fatal("redacted copy missing from store")
	}
	if _, err := os.Stat(filepath.Join(storeRoot, "sessions", "s-raw")); err == nil {
		t.Fatal("unredacted session must not upload")
	}
}

func TestDryRunUploadsNothing(t *testing.T) {
	tmp := t.TempDir()
	archiveRoot := filepath.Join(tmp, "archive")
	storeRoot := filepath.Join(tmp, "store")
	dir := filepath.Join(archiveRoot, "sessions", "s1")
	writeManifest(t, dir, okManifest())
	os.WriteFile(filepath.Join(dir, "redacted.jsonl"), []byte("{}\n"), 0o644)

	store, _ := NewStore("file://" + storeRoot)
	stats, err := Run(store, archiveRoot, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Uploaded != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	if _, err := os.Stat(filepath.Join(storeRoot, "sessions")); err == nil {
		t.Fatal("dry-run wrote to the store")
	}
}

func TestNewStoreRejectsUnknownSchemes(t *testing.T) {
	if _, err := NewStore("gs://bucket/prefix"); err == nil || !strings.Contains(err.Error(), "file://") {
		t.Fatalf("err = %v", err)
	}
}

func TestSharedManifestMasksHomePaths(t *testing.T) {
	m := &manifest.Manifest{Cwd: "/home/u/repo", Source: manifest.Source{Path: "/home/u/.claude/x.jsonl"}}
	shared, err := SharedManifest(m, "/home/u")
	if err != nil {
		t.Fatal(err)
	}
	text := string(shared)
	if strings.Contains(text, "/home/u") || !strings.Contains(text, "~/repo") {
		t.Fatalf("shared manifest leaks paths: %s", text)
	}
}

func TestFileStoreReadsBack(t *testing.T) {
	root := t.TempDir()
	store, err := NewStore("file://" + root)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UploadData("sessions/s1/manifest.json", []byte(`{"title":"x"}`)); err != nil {
		t.Fatal(err)
	}
	if err := store.UploadData("sessions/s2/redacted.jsonl", []byte("{}\n")); err != nil {
		t.Fatal(err)
	}

	data, err := store.Get("sessions/s1/manifest.json")
	if err != nil || string(data) != `{"title":"x"}` {
		t.Fatalf("get = %q, %v", data, err)
	}

	keys, err := store.List("sessions/")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"sessions/s1/manifest.json", "sessions/s2/redacted.jsonl"}
	if !slices.Equal(keys, want) {
		t.Errorf("list = %v, want %v", keys, want)
	}

	if _, err := store.Get("sessions/nope/manifest.json"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing object err = %v, want ErrNotFound", err)
	}
}

func TestFileStoreRejectsInvalidKeysBeforeFilesystemAccess(t *testing.T) {
	tests := []struct {
		name string
		key  func(parent string) string
	}{
		{name: "empty", key: func(string) string { return "" }},
		{name: "current directory", key: func(string) string { return "." }},
		{name: "root", key: func(string) string { return "/" }},
		{name: "parent traversal", key: func(string) string { return "../outside.txt" }},
		{name: "nested parent traversal", key: func(string) string { return "sessions/../../outside.txt" }},
		{name: "current directory segment", key: func(string) string { return "sessions/./manifest.json" }},
		{name: "empty segment", key: func(string) string { return "sessions//manifest.json" }},
		{name: "backslash traversal", key: func(string) string { return `..\outside.txt` }},
		{name: "backslash separator", key: func(string) string { return `sessions\s1\manifest.json` }},
		{name: "windows drive", key: func(string) string { return "C:/outside.txt" }},
		{name: "absolute", key: func(parent string) string { return filepath.Join(parent, "outside.txt") }},
	}
	operations := []struct {
		name string
		run  func(fileStore, string, string) error
	}{
		{
			name: "upload",
			run: func(store fileStore, key, source string) error {
				return store.Upload(key, source)
			},
		},
		{
			name: "upload data",
			run: func(store fileStore, key, _ string) error {
				return store.UploadData(key, []byte("replacement"))
			},
		},
		{
			name: "get",
			run: func(store fileStore, key, _ string) error {
				_, err := store.Get(key)
				return err
			},
		},
	}

	for _, test := range tests {
		for _, operation := range operations {
			t.Run(test.name+"/"+operation.name, func(t *testing.T) {
				parent := t.TempDir()
				root := filepath.Join(parent, "store")
				outside := filepath.Join(parent, "outside.txt")
				const sentinel = "outside data"
				if err := os.WriteFile(outside, []byte(sentinel), 0o644); err != nil {
					t.Fatal(err)
				}

				err := operation.run(fileStore{root: root}, test.key(parent), outside)
				if err == nil || !strings.Contains(err.Error(), "invalid file store object key") {
					t.Fatalf("error = %v, want actionable invalid-key error", err)
				}
				data, err := os.ReadFile(outside)
				if err != nil {
					t.Fatal(err)
				}
				if string(data) != sentinel {
					t.Fatalf("outside file changed to %q", data)
				}
				if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("store root was touched: %v", err)
				}
			})
		}
	}
}
