package viewer

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/team-poem/kleos/pkg/prlink"
	"github.com/team-poem/kleos/pkg/syncer"
)

// fakeStore is an in-memory StoreBackend: the viewer must work against the
// port, not against a filesystem.
type fakeStore struct {
	mu        sync.Mutex
	objects   map[string][]byte
	listCalls int
	failList  bool
}

func newFakeStore() *fakeStore { return &fakeStore{objects: map[string][]byte{}} }

func (s *fakeStore) put(relPath string, data []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.objects[relPath] = data
}

func (s *fakeStore) Upload(relPath, sourcePath string) error {
	data, err := os.ReadFile(sourcePath)
	if err != nil {
		return err
	}
	s.put(relPath, data)
	return nil
}

func (s *fakeStore) UploadData(relPath string, data []byte) error {
	s.put(relPath, data)
	return nil
}

func (s *fakeStore) Get(relPath string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, ok := s.objects[relPath]
	if !ok {
		return nil, fmt.Errorf("%s: %w", relPath, syncer.ErrNotFound)
	}
	return data, nil
}

func (s *fakeStore) List(prefix string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listCalls++
	if s.failList {
		return nil, fmt.Errorf("store unreachable")
	}
	var keys []string
	for key := range s.objects {
		if strings.HasPrefix(key, prefix) {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys, nil
}

// fixtureStore mirrors what `kleos sync` uploads: a shared manifest plus the
// redacted conversation, and nothing else.
func fixtureStore(t *testing.T) *fakeStore {
	t.Helper()
	store := newFakeStore()
	manifest := map[string]any{
		"title":   "<img src=x onerror=alert(1)>", // teammate-controlled — must render escaped
		"repo":    map[string]any{"canonicalId": "github.com/team-poem/kleos"},
		"cwd":     "~/lunch/kleos",
		"usage":   map[string]any{"inputTokens": 2000, "outputTokens": 300},
		"commits": []any{map[string]any{"sha": "beef1234cafe", "evidence": []any{"bash-output"}}},
		"counts":  map[string]any{"humanPrompts": 2},
		"source":  map[string]any{"path": "~/.claude/projects/x/s1.jsonl"},
	}
	data, _ := json.Marshal(manifest)
	store.put("sessions/s1/manifest.json", data)

	line, _ := json.Marshal(map[string]any{
		"type": "user", "timestamp": "2026-08-07T02:00:00Z",
		"message": map[string]any{"content": "why did we drop the trailer-only design"},
	})
	store.put("sessions/s1/redacted.jsonl", append(line, '\n'))
	return store
}

func TestStoreSourceServesTeammateSessions(t *testing.T) {
	server := &Server{Source: FromStore(fixtureStore(t), "s3://team-archive/kleos")}

	status, body := get(t, server, "/")
	if status != 200 {
		t.Fatalf("list status = %d", status)
	}
	if !strings.Contains(body, "team store · s3://team-archive/kleos") {
		t.Error("header does not say which archive is being served")
	}
	if strings.Contains(body, "<img src=x") || !strings.Contains(body, "&lt;img") {
		t.Error("teammate-controlled title is not escaped")
	}
	if !strings.Contains(body, "github.com/team-poem/kleos") {
		t.Error("session row missing from the team list")
	}

	// The conversation comes from redacted.jsonl — the original never left the
	// machine that produced it.
	status, body = get(t, server, "/s/s1")
	if status != 200 || !strings.Contains(body, "why did we drop the trailer-only design") {
		t.Fatalf("timeline: status=%d", status)
	}

	status, body = get(t, server, "/c/beef12")
	if status != 200 || !strings.Contains(body, "confirmed") {
		t.Fatalf("commit deep link: status=%d", status)
	}
}

func TestStoreDeepLinkServesRedactedSessionToIndependentClients(t *testing.T) {
	const (
		redactedText = "shared synthetic redacted conversation"
		rawText      = "synthetic raw conversation must stay hidden"
	)

	store := fixtureStore(t)
	line, err := json.Marshal(map[string]any{
		"type": "user", "timestamp": "2026-08-09T02:00:00Z",
		"message": map[string]any{"content": redactedText},
	})
	if err != nil {
		t.Fatal(err)
	}
	store.put("sessions/s1/redacted.jsonl", append(line, '\n'))
	// A defensive poison object proves the viewer reads redacted.jsonl rather
	// than a transcript object even if a malformed store contains one.
	store.put("sessions/s1/transcript.jsonl", []byte(rawText+"\n"))

	ts := httptest.NewServer((&Server{Source: FromStore(store, "synthetic team store")}).Handler())
	defer ts.Close()

	comment := prlink.Comment(ts.URL, prlink.Ref{Repo: "github.com/team-poem/kleos", Number: "159"}, []prlink.Session{{
		ID: "s1", Title: "synthetic teammate session", Prompts: 1,
	}})
	start := strings.Index(comment, "](")
	if start == -1 {
		t.Fatalf("session link missing from comment:\n%s", comment)
	}
	start += len("](")
	end := strings.Index(comment[start:], ")")
	if end == -1 {
		t.Fatalf("session link is malformed:\n%s", comment)
	}
	sessionURL := comment[start : start+end]
	if want := ts.URL + "/s/s1"; sessionURL != want {
		t.Fatalf("session link = %q, want %q", sessionURL, want)
	}

	for _, user := range []string{"author", "teammate"} {
		t.Run(user, func(t *testing.T) {
			client := &http.Client{}
			resp, err := client.Get(sessionURL)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d", resp.StatusCode)
			}
			if !strings.Contains(string(body), redactedText) {
				t.Fatal("redacted conversation missing")
			}
			if strings.Contains(string(body), rawText) {
				t.Fatal("raw transcript content reached the viewer")
			}
		})
	}
}

func TestStoreSourceReportsUnsyncedConversation(t *testing.T) {
	store := fixtureStore(t)
	store.mu.Lock()
	delete(store.objects, "sessions/s1/redacted.jsonl")
	store.mu.Unlock()

	server := &Server{Source: FromStore(store, "file:///team")}
	status, body := get(t, server, "/s/s1")
	if status != 404 {
		t.Fatalf("status = %d, want 404", status)
	}
	if !strings.Contains(body, "not available") {
		t.Errorf("unhelpful body: %s", body)
	}
}

func TestStoreSourceIgnoresUnrelatedObjects(t *testing.T) {
	store := fixtureStore(t)
	store.put("sessions/README.md", []byte("hi"))
	store.put("sessions/s1/extra/manifest.json", []byte("{}"))
	store.put("other/manifest.json", []byte("{}"))

	idx, err := FromStore(store, "x").Index()
	if err != nil {
		t.Fatal(err)
	}
	if len(idx.Sessions) != 1 {
		t.Fatalf("sessions = %d, want 1: %v", len(idx.Sessions), idx.Sessions)
	}
}

func TestStoreSourceCachesTheIndex(t *testing.T) {
	store := fixtureStore(t)
	source := FromStore(store, "x")
	for range 3 {
		if _, err := source.Index(); err != nil {
			t.Fatal(err)
		}
	}
	if store.listCalls != 1 {
		t.Errorf("list calls = %d, want 1 (index should be cached)", store.listCalls)
	}

	// Past the TTL the store is consulted again — a teammate syncing must
	// show up without a restart.
	concrete := source.(*storeSource)
	concrete.now = func() time.Time { return time.Now().Add(2 * concrete.ttl) }
	if _, err := source.Index(); err != nil {
		t.Fatal(err)
	}
	if store.listCalls != 2 {
		t.Errorf("list calls = %d, want 2 after the ttl expired", store.listCalls)
	}
}

func TestStoreSourceSurfacesAnUnreachableStore(t *testing.T) {
	store := fixtureStore(t)
	store.failList = true
	server := &Server{Source: FromStore(store, "x")}
	if status, _ := get(t, server, "/"); status != 404 {
		t.Errorf("status = %d, want 404 when the store cannot be listed", status)
	}
}

func TestLocalSourceReportsMissingOriginal(t *testing.T) {
	root := fixtureArchive(t)
	manifestPath := filepath.Join(root, "sessions", "s1", "manifest.json")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	m["source"] = map[string]any{"path": filepath.Join(root, "gone.jsonl")}
	patched, _ := json.Marshal(m)
	if err := os.WriteFile(manifestPath, patched, 0o644); err != nil {
		t.Fatal(err)
	}

	server := &Server{Source: Local(root)}
	status, body := get(t, server, "/s/s1")
	if status != 404 || !strings.Contains(body, "not available") {
		t.Fatalf("status = %d, body = %s", status, body)
	}
}

func TestPRRouteResolvesTheDeepLink(t *testing.T) {
	store := fixtureStore(t)
	// Same shape the indexer sees: pr-link evidence on the manifest.
	data, _ := store.Get("sessions/s1/manifest.json")
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	m["prs"] = []any{map[string]any{"number": float64(159), "url": "https://github.com/team-poem/kleos/pull/159"}}
	patched, _ := json.Marshal(m)
	store.put("sessions/s1/manifest.json", patched)

	server := &Server{Source: FromStore(store, "team")}

	status, body := get(t, server, "/pr/team-poem/kleos/159")
	if status != 200 {
		t.Fatalf("status = %d", status)
	}
	if !strings.Contains(body, "/s/s1") {
		t.Error("pr page does not link the session that produced it")
	}
	if strings.Contains(body, "<img src=x") || !strings.Contains(body, "&lt;img") {
		t.Error("session title is not escaped on the pr page")
	}
	if !strings.Contains(body, "https://github.com/team-poem/kleos/pull/159") {
		t.Error("link back to the pull request is missing")
	}

	// The short form works too — that is what a bare `#159` renders to.
	if status, _ := get(t, server, "/pr/159"); status != 200 {
		t.Errorf("short form status = %d", status)
	}
	// Another repo's PR 159 is not this one.
	if status, _ := get(t, server, "/pr/other/repo/159"); status != 404 {
		t.Errorf("cross-repo status = %d, want 404", status)
	}
	if status, _ := get(t, server, "/pr/team-poem/kleos/999"); status != 404 {
		t.Errorf("unknown pr status = %d, want 404", status)
	}
}
