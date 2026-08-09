// Package archive owns the on-disk layout (~/.kleos/archive) and the
// incremental indexer. index.json stays byte-compatible with schema v1.
package archive

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/team-poem/kleos/pkg/gitx"
	"github.com/team-poem/kleos/pkg/join"
	"github.com/team-poem/kleos/pkg/manifest"
	"github.com/team-poem/kleos/pkg/prlink"
	"github.com/team-poem/kleos/pkg/transcript"
)

// IndexWriterVersion is independent from the archive schema version. It lets
// resident writers detect another, older process that would otherwise rewrite
// index.json without additive fields introduced by newer binaries.
const IndexWriterVersion = 1

func DefaultRoot() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".kleos", "archive")
}

func DefaultTranscriptsRoot() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude", "projects")
}

type SessionRow struct {
	MtimeMs         float64   `json:"mtimeMs"`
	Title           string    `json:"title"`
	Repo            string    `json:"repo"`
	Branches        []string  `json:"branches"`
	TimeRange       [2]string `json:"timeRange"`
	Commits         int       `json:"commits"`
	InferredCommits int       `json:"inferredCommits"`
	PRs             int       `json:"prs"`
	HumanPrompts    int       `json:"humanPrompts"`
}

type CommitEntry struct {
	Sessions  []string `json:"sessions"`
	Repo      string   `json:"repo"`
	Confirmed bool     `json:"confirmed"`
}

// PREntry is the pull-request reverse map, keyed by prlink.Ref.Key()
// ("github.com/org/repo#12"). It is additive to the schema-v1 index: an older
// index.json simply has none, and the next `kleos index` fills it in.
type PREntry struct {
	Sessions []string `json:"sessions"`
	Repo     string   `json:"repo"`
	Number   string   `json:"number"`
	URL      string   `json:"url"`
}

type Index struct {
	Sessions      map[string]SessionRow  `json:"sessions"`
	Commits       map[string]CommitEntry `json:"commits"`
	PRs           map[string]PREntry     `json:"prs,omitempty"`
	WriterVersion int                    `json:"writerVersion,omitempty"`
	GeneratedAt   string                 `json:"generatedAt"`
}

func newIndex() *Index {
	return &Index{
		Sessions:      map[string]SessionRow{},
		Commits:       map[string]CommitEntry{},
		PRs:           map[string]PREntry{},
		WriterVersion: IndexWriterVersion,
	}
}

func LoadIndex(root string) (*Index, error) {
	data, err := os.ReadFile(filepath.Join(root, "index.json"))
	if err != nil {
		return nil, err
	}
	idx := &Index{
		Sessions: map[string]SessionRow{},
		Commits:  map[string]CommitEntry{},
		PRs:      map[string]PREntry{},
	}
	if err := json.Unmarshal(data, idx); err != nil {
		return nil, err
	}
	if idx.PRs == nil {
		idx.PRs = map[string]PREntry{} // index written before PR reverse lookup existed
	}
	return idx, nil
}

// CheckIndexWriterCompatibility protects the resident watch path from an
// older binary that rewrites index.json without fields the current binary
// owns. A missing index is safe: the current writer will create it. A legacy
// index remains readable and can be upgraded explicitly with `kleos index
// --all`, but watch refuses to normalize the evidence of version skew away.
func CheckIndexWriterCompatibility(root string) error {
	data, err := os.ReadFile(filepath.Join(root, "index.json"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("check index writer compatibility: %w", err)
	}
	var signal struct {
		WriterVersion int `json:"writerVersion"`
	}
	if err := json.Unmarshal(data, &signal); err != nil {
		return fmt.Errorf("check index writer compatibility: %w", err)
	}
	if signal.WriterVersion == IndexWriterVersion {
		return nil
	}
	if signal.WriterVersion == 0 {
		return fmt.Errorf("index writer compatibility signal is missing; another kleos watch may be running an older binary: stop all kleos watch processes, upgrade kleos, run \"kleos index --all\", then restart \"kleos watch\"")
	}
	return fmt.Errorf("index writer version %d is incompatible with this binary (version %d): stop all kleos watch processes, use one upgraded kleos binary to run \"kleos index --all\", then restart \"kleos watch\"", signal.WriterVersion, IndexWriterVersion)
}

func loadOrEmptyIndex(root string) *Index {
	if idx, err := LoadIndex(root); err == nil {
		return idx
	}
	return newIndex() // regenerable — rebuild on absence or corruption
}

func SessionDir(root, sessionID string) string {
	return filepath.Join(root, "sessions", sessionID)
}

func LoadManifest(root, sessionID string) (*manifest.Manifest, error) {
	data, err := os.ReadFile(filepath.Join(SessionDir(root, sessionID), "manifest.json"))
	if err != nil {
		return nil, err
	}
	var m manifest.Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

func ListTranscriptFiles(transcriptsRoot string) []string {
	projects, err := os.ReadDir(transcriptsRoot)
	if err != nil {
		return nil
	}
	var files []string
	for _, p := range projects {
		entries, err := os.ReadDir(filepath.Join(transcriptsRoot, p.Name()))
		if err != nil {
			continue // not a directory or unreadable — skip, never abort
		}
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".jsonl") {
				files = append(files, filepath.Join(transcriptsRoot, p.Name(), e.Name()))
			}
		}
	}
	sort.Strings(files)
	return files
}

type IndexStats struct {
	Scanned    int
	Indexed    int
	IndexedIDs []string
	Skipped    int
	BadLines   int
	Commits    int
	Inferred   int
	Errors     int
}

type IndexOptions struct {
	Root            string
	TranscriptsRoot string
	All             bool
	ResolveRepo     func(string) string
	ListCommits     func(cwd, since, until string) []gitx.UserCommit
	Log             func(string)
}

func (o *IndexOptions) fill() {
	if o.Root == "" {
		o.Root = DefaultRoot()
	}
	if o.TranscriptsRoot == "" {
		o.TranscriptsRoot = DefaultTranscriptsRoot()
	}
	if o.ResolveRepo == nil {
		o.ResolveRepo = gitx.CanonicalRepoID
	}
	if o.ListCommits == nil {
		o.ListCommits = gitx.ListUserCommits
	}
	if o.Log == nil {
		o.Log = func(string) {}
	}
}

// IndexTranscripts scans transcripts, writes one manifest per session, and
// aggregates index.json with a commit reverse map. Incremental via mtime
// unless All.
func IndexTranscripts(opts IndexOptions) (*Index, IndexStats, error) {
	opts.fill()
	files := ListTranscriptFiles(opts.TranscriptsRoot)
	var idx *Index
	if opts.All {
		idx = newIndex()
	} else {
		idx = loadOrEmptyIndex(opts.Root)
	}
	stats := IndexStats{Scanned: len(files)}

	for _, file := range files {
		sessionID := strings.TrimSuffix(filepath.Base(file), ".jsonl")
		info, err := os.Stat(file)
		if err != nil {
			stats.Errors++
			continue
		}
		mtimeMs := float64(info.ModTime().UnixMilli())
		if known, ok := idx.Sessions[sessionID]; ok && !opts.All && known.MtimeMs == mtimeMs {
			stats.Skipped++
			continue
		}

		events, badLines, err := transcript.Read(file)
		if err != nil {
			stats.Errors++
			opts.Log("failed " + sessionID + ": " + err.Error())
			continue
		}
		stats.BadLines += badLines

		m := manifest.Build(events, sessionID, file, opts.ResolveRepo)
		// E2/E3: user commits in the session window join as graded candidates.
		candidates := opts.ListCommits(m.Cwd, m.TimeRange[0], m.TimeRange[1])
		m.Commits = join.MergeCandidates(m.Commits, sessionID, m.Repo.CanonicalID, candidates)

		if err := writeJSON(filepath.Join(SessionDir(opts.Root, sessionID), "manifest.json"), m); err != nil {
			stats.Errors++
			continue
		}

		confirmed, inferred := idx.Add(sessionID, mtimeMs, &m)
		stats.Commits += confirmed
		stats.Inferred += inferred
		stats.Indexed++
		stats.IndexedIDs = append(stats.IndexedIDs, sessionID)
	}

	idx.GeneratedAt = time.Now().UTC().Format(time.RFC3339)
	idx.WriterVersion = IndexWriterVersion
	if err := writeJSON(filepath.Join(opts.Root, "index.json"), idx); err != nil {
		return idx, stats, err
	}
	return idx, stats, nil
}

// Add folds one manifest into the index: the session row plus the commit
// reverse map with evidence grading. It is the single place that turns a
// manifest into index rows, whether the manifest was just built from a local
// transcript or fetched from the team store.
func (idx *Index) Add(sessionID string, mtimeMs float64, m *manifest.Manifest) (confirmed, inferred int) {
	for _, c := range m.Commits {
		if join.IsConfirmed(c) {
			confirmed++
		} else {
			inferred++
		}
		entry := idx.Commits[c.Sha]
		if !slices.Contains(entry.Sessions, sessionID) {
			entry.Sessions = append(entry.Sessions, sessionID)
		}
		if c.Repo != "" {
			entry.Repo = c.Repo
		}
		entry.Confirmed = entry.Confirmed || join.IsConfirmed(c)
		idx.Commits[c.Sha] = entry
	}
	for _, ref := range prlink.FromManifest(m.Repo.CanonicalID, m.PRs) {
		entry := idx.PRs[ref.Key()]
		if !slices.Contains(entry.Sessions, sessionID) {
			entry.Sessions = append(entry.Sessions, sessionID)
		}
		entry.Repo, entry.Number = ref.Repo, ref.Number
		if entry.URL == "" {
			entry.URL = ref.URL
		}
		idx.PRs[ref.Key()] = entry
	}
	idx.Sessions[sessionID] = SessionRow{
		MtimeMs:         mtimeMs,
		Title:           m.Title,
		Repo:            m.Repo.CanonicalID,
		Branches:        m.Branches,
		TimeRange:       m.TimeRange,
		Commits:         confirmed,
		InferredCommits: inferred,
		PRs:             len(m.PRs),
		HumanPrompts:    m.Counts.HumanPrompts,
	}
	return confirmed, inferred
}

// IndexFromManifests aggregates manifests that were not produced here — the
// shared copies in a team store carry no index.json, so a reader rebuilds one
// in memory.
func IndexFromManifests(manifests map[string]*manifest.Manifest) *Index {
	idx := newIndex()
	ids := make([]string, 0, len(manifests))
	for id := range manifests {
		ids = append(ids, id)
	}
	sort.Strings(ids) // deterministic commit-entry session order
	for _, id := range ids {
		if m := manifests[id]; m != nil {
			idx.Add(id, 0, m)
		}
	}
	idx.GeneratedAt = time.Now().UTC().Format(time.RFC3339)
	return idx
}

type Found struct {
	Kind       string // "session" | "commit" | "pr" | "none"
	Shas       []string
	PRs        []string // index keys, e.g. github.com/team-poem/kleos#159
	SessionIDs []string
}

// FindPR resolves a pull-request reference. A bare number matches across
// repos, because that is how people refer to PRs out loud.
func (idx *Index) FindPR(ref prlink.Ref) Found {
	var keys []string
	seen := map[string]bool{}
	for key, entry := range idx.PRs {
		if entry.Number != ref.Number {
			continue
		}
		if ref.Repo != "" && entry.Repo != ref.Repo {
			continue
		}
		keys = append(keys, key)
		for _, id := range entry.Sessions {
			seen[id] = true
		}
	}
	if len(keys) == 0 {
		return Found{Kind: "none"}
	}
	sort.Strings(keys)
	ids := make([]string, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return Found{Kind: "pr", PRs: keys, SessionIDs: ids}
}

// Find matches a query against session-id prefixes first, then commit-sha
// prefixes, then pull requests. An explicit PR shape (`#12`, a pull url,
// `org/repo#12`) short-circuits: nothing else can be meant by it.
func (idx *Index) Find(query string) Found {
	q := strings.ToLower(query)
	if ref, ok := prlink.ParseRef(query); ok && (ref.Repo != "" || strings.HasPrefix(query, "#")) {
		return idx.FindPR(ref)
	}
	var sessions []string
	for id := range idx.Sessions {
		if strings.HasPrefix(strings.ToLower(id), q) {
			sessions = append(sessions, id)
		}
	}
	sort.Strings(sessions)
	if len(sessions) > 0 {
		return Found{Kind: "session", SessionIDs: sessions}
	}
	var shas []string
	seen := map[string]bool{}
	for sha := range idx.Commits {
		if strings.HasPrefix(sha, q) {
			shas = append(shas, sha)
			for _, id := range idx.Commits[sha].Sessions {
				seen[id] = true
			}
		}
	}
	sort.Strings(shas)
	if len(shas) > 0 {
		ids := make([]string, 0, len(seen))
		for id := range seen {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		return Found{Kind: "commit", Shas: shas, SessionIDs: ids}
	}
	// A bare number is a PR only once nothing else claimed it — short shas
	// are digits too.
	if ref, ok := prlink.ParseRef(query); ok {
		return idx.FindPR(ref)
	}
	return Found{Kind: "none"}
}
