package viewer

import (
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixtureArchive(t *testing.T) string {
	t.Helper()
	tmp := t.TempDir()
	sessionDir := filepath.Join(tmp, "sessions", "s1")
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatal(err)
	}
	transcriptPath := filepath.Join(tmp, "source.jsonl")
	line, _ := json.Marshal(map[string]any{
		"type": "user", "timestamp": "2026-08-04T01:00:00Z",
		"message": map[string]any{"content": "find the bug"},
	})
	os.WriteFile(transcriptPath, append(line, '\n'), 0o644)

	manifest := map[string]any{
		"title":   "<img src=x onerror=alert(1)>", // user-controlled — must render escaped
		"repo":    map[string]any{"canonicalId": "g/t/r"},
		"usage":   map[string]any{"inputTokens": 1000, "outputTokens": 100},
		"commits": []any{map[string]any{"sha": "abc1234", "evidence": []any{"bash-output"}}},
		"source":  map[string]any{"path": transcriptPath},
	}
	mdata, _ := json.Marshal(manifest)
	os.WriteFile(filepath.Join(sessionDir, "manifest.json"), mdata, 0o644)

	index := map[string]any{
		"sessions": map[string]any{"s1": map[string]any{
			"title": "<img src=x onerror=alert(1)>", "repo": "g/t/r", "commits": 1,
			"humanPrompts": 1, "timeRange": []any{"a", "b"},
		}},
		"commits": map[string]any{"abc1234": map[string]any{
			"sessions": []any{"s1"}, "repo": "g/t/r", "confirmed": true,
		}},
	}
	idata, _ := json.Marshal(index)
	os.WriteFile(filepath.Join(tmp, "index.json"), idata, 0o644)
	return tmp
}

func get(t *testing.T, server *Server, path string) (int, string) {
	t.Helper()
	ts := httptest.NewServer(server.Handler())
	defer ts.Close()
	resp, err := ts.Client().Get(ts.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

func TestListEscapesTitles(t *testing.T) {
	server := &Server{Source: Local(fixtureArchive(t))}
	status, body := get(t, server, "/")
	if status != 200 {
		t.Fatalf("status = %d", status)
	}
	if strings.Contains(body, "<img src=x") {
		t.Fatal("unescaped user-controlled title")
	}
	if !strings.Contains(body, "&lt;img") {
		t.Fatal("escaped title missing entirely")
	}
}

func TestTimelineAndCommitRoutes(t *testing.T) {
	server := &Server{Source: Local(fixtureArchive(t))}

	status, body := get(t, server, "/s/s1")
	if status != 200 || !strings.Contains(body, "find the bug") {
		t.Fatalf("timeline: status=%d", status)
	}

	status, body = get(t, server, "/c/abc12")
	if status != 200 || !strings.Contains(body, "confirmed") {
		t.Fatalf("commit page: status=%d", status)
	}

	status, _ = get(t, server, "/c/ffffff")
	if status != 404 {
		t.Fatalf("missing commit: status=%d", status)
	}
}
