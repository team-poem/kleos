package watcher

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeSession(t *testing.T, transcriptsRoot, name string) {
	t.Helper()
	line, _ := json.Marshal(map[string]any{
		"type": "user", "timestamp": "2026-08-04T01:00:00Z",
		"message": map[string]any{"content": "hello"},
	})
	dir := filepath.Join(transcriptsRoot, "proj-a")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".jsonl"), append(line, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRunCycleRejectsAnOldWriterRewrite(t *testing.T) {
	tmp := t.TempDir()
	opts := Options{
		Root:            filepath.Join(tmp, "archive"),
		TranscriptsRoot: filepath.Join(tmp, "projects"),
	}
	writeSession(t, opts.TranscriptsRoot, "w1")
	if _, err := RunCycle(opts); err != nil {
		t.Fatal(err)
	}

	indexPath := filepath.Join(opts.Root, "index.json")
	data, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	var oldShape map[string]any
	if err := json.Unmarshal(data, &oldShape); err != nil {
		t.Fatal(err)
	}
	delete(oldShape, "writerVersion")
	delete(oldShape, "prs")
	rewritten, err := json.MarshalIndent(oldShape, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	rewritten = append(rewritten, '\n')
	if err := os.WriteFile(indexPath, rewritten, 0o644); err != nil {
		t.Fatal(err)
	}

	_, err = RunCycle(opts)
	if err == nil {
		t.Fatal("old-shape rewrite was not detected")
	}
	for _, want := range []string{"older binary", "stop all kleos watch processes", "kleos index --all", "restart \"kleos watch\""} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not contain %q", err, want)
		}
	}
	after, readErr := os.ReadFile(indexPath)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if !bytes.Equal(after, rewritten) {
		t.Fatal("guard rewrote index.json and hid the stale-writer evidence")
	}
}

func TestRunCycleIndexesRedactsAndIsIncremental(t *testing.T) {
	tmp := t.TempDir()
	opts := Options{
		Root:            filepath.Join(tmp, "archive"),
		TranscriptsRoot: filepath.Join(tmp, "projects"),
	}
	writeSession(t, opts.TranscriptsRoot, "w1")

	result, err := RunCycle(opts)
	if err != nil {
		t.Fatal(err)
	}
	if result.Indexed != 1 || result.Redacted != 1 || result.Uploaded != 0 {
		t.Fatalf("result = %+v", result)
	}
	for _, f := range []string{"manifest.json", "redacted.jsonl"} {
		if _, err := os.Stat(filepath.Join(opts.Root, "sessions", "w1", f)); err != nil {
			t.Fatalf("missing %s", f)
		}
	}

	again, err := RunCycle(opts)
	if err != nil {
		t.Fatal(err)
	}
	if again.Indexed != 0 {
		t.Fatalf("second cycle should be a no-op, got %+v", again)
	}
}
