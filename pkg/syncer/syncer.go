// Package syncer uploads shareable session copies to a team store. It is
// fail-closed (spec §1 decision 5): absence of proof means no upload, and the
// original transcript is never a candidate — it does not appear anywhere in
// this package on purpose.
package syncer

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/team-poem/kleos/pkg/archive"
	"github.com/team-poem/kleos/pkg/manifest"
	"github.com/team-poem/kleos/pkg/redact"
)

func ConfigPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".kleos", "config.json")
}

type Config struct {
	Store string `json:"store,omitempty"`
	// Viewer is the base url teammates open — the local viewer by default,
	// or wherever the team hosts one. PR comment links are built from it.
	Viewer string `json:"viewer,omitempty"`
}

func LoadConfig() Config {
	var cfg Config
	if data, err := os.ReadFile(ConfigPath()); err == nil {
		_ = json.Unmarshal(data, &cfg)
	}
	return cfg
}

func SaveConfig(cfg Config) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(ConfigPath()), 0o755); err != nil {
		return err
	}
	return os.WriteFile(ConfigPath(), append(data, '\n'), 0o644)
}

// ErrNotFound lets a reader tell "this object is not in the store" apart from
// "the store is broken" — the viewer renders 404 for one and 500 for the
// other.
var ErrNotFound = errors.New("not found in store")

// Store is the StoreBackend port (spec 6-3). The file:// backend covers a
// mounted shared folder or NAS; the s3:// backend (s3.go) covers self-hosted
// S3-compatible object storage, which is the MVP team store.
//
// The write half is what `kleos sync` uses; the read half is what a viewer
// serving someone else's sessions uses. Both halves are one port because both
// backends can do both, and a store you can write but not read is useless to
// a team.
type Store interface {
	Upload(relPath, sourcePath string) error
	UploadData(relPath string, data []byte) error
	Get(relPath string) ([]byte, error)
	List(prefix string) ([]string, error)
}

type fileStore struct{ root string }

func (s fileStore) resolve(relPath string) (string, error) {
	if relPath == "" {
		return "", fmt.Errorf("invalid file store object key %q: key must not be empty", relPath)
	}
	if strings.Contains(relPath, `\`) {
		return "", fmt.Errorf("invalid file store object key %q: use forward slashes only", relPath)
	}
	if filepath.IsAbs(relPath) || strings.HasPrefix(relPath, "/") || hasWindowsDrivePrefix(relPath) {
		return "", fmt.Errorf("invalid file store object key %q: key must be relative", relPath)
	}
	for _, segment := range strings.Split(relPath, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return "", fmt.Errorf("invalid file store object key %q: path segments must be non-empty and must not be . or ..", relPath)
		}
	}
	return filepath.Join(s.root, filepath.FromSlash(relPath)), nil
}

func hasWindowsDrivePrefix(path string) bool {
	if len(path) < 2 || path[1] != ':' {
		return false
	}
	first := path[0]
	return first >= 'a' && first <= 'z' || first >= 'A' && first <= 'Z'
}

func (s fileStore) target(relPath string) (string, error) {
	target, err := s.resolve(relPath)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", err
	}
	return target, nil
}

func (s fileStore) Upload(relPath, sourcePath string) error {
	target, err := s.target(relPath)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(sourcePath)
	if err != nil {
		return err
	}
	return os.WriteFile(target, data, 0o644)
}

func (s fileStore) UploadData(relPath string, data []byte) error {
	target, err := s.target(relPath)
	if err != nil {
		return err
	}
	return os.WriteFile(target, data, 0o644)
}

func (s fileStore) Get(relPath string) ([]byte, error) {
	target, err := s.resolve(relPath)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(target)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%s: %w", relPath, ErrNotFound)
	}
	return data, err
}

func (s fileStore) List(prefix string) ([]string, error) {
	var keys []string
	err := filepath.WalkDir(s.root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return nil // an unreadable corner of the store is not a reason to serve nothing
		}
		rel, relErr := filepath.Rel(s.root, path)
		if relErr != nil {
			return nil
		}
		key := filepath.ToSlash(rel)
		if strings.HasPrefix(key, prefix) {
			keys = append(keys, key)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(keys)
	return keys, nil
}

func NewStore(storeURL string) (Store, error) {
	if root, ok := strings.CutPrefix(storeURL, "file://"); ok {
		return fileStore{root: root}, nil
	}
	if strings.HasPrefix(storeURL, "s3://") {
		return newS3Store(storeURL)
	}
	return nil, fmt.Errorf("unsupported store url %q — file:// and s3:// are implemented", storeURL)
}

type Eligibility struct {
	OK     bool
	Reason string
}

type FileFacts struct {
	RedactedExists  bool
	RedactedMtimeMs float64
	SourceMtimeMs   float64
}

// Eligible applies the fail-closed rules.
func Eligible(m *manifest.Manifest, facts FileFacts) Eligibility {
	if !facts.RedactedExists {
		return Eligibility{false, "no redacted copy"}
	}
	if !m.Redaction.Applied {
		return Eligibility{false, "redaction not applied"}
	}
	if m.Redaction.RulesVersion == nil || *m.Redaction.RulesVersion != redact.RulesVersion {
		return Eligibility{false, fmt.Sprintf("stale rules (current v%d)", redact.RulesVersion)}
	}
	if facts.SourceMtimeMs > 0 && facts.RedactedMtimeMs > 0 && facts.RedactedMtimeMs < facts.SourceMtimeMs {
		return Eligibility{false, "redacted copy is older than the source transcript"}
	}
	return Eligibility{true, "ok"}
}

// SharedManifest masks machine-local paths (spec 4-4: cwd is masked in shared
// copies). The local manifest keeps them for local viewing.
func SharedManifest(m *manifest.Manifest, home string) ([]byte, error) {
	data, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	var generic any
	if err := json.Unmarshal(data, &generic); err != nil {
		return nil, err
	}
	hits := redact.Hits{}
	masked := maskStrings(generic, home, hits)
	out, err := json.MarshalIndent(masked, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

func maskStrings(value any, home string, hits redact.Hits) any {
	switch v := value.(type) {
	case string:
		return redact.String(v, home, hits)
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = maskStrings(item, home, hits)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, item := range v {
			out[redact.String(k, home, hits)] = maskStrings(item, home, hits)
		}
		return out
	default:
		return value
	}
}

type Skip struct {
	ID     string
	Reason string
}

type Stats struct {
	Uploaded int
	Skipped  []Skip
	DryRun   bool
}

// Run uploads redacted.jsonl plus the shared manifest for every eligible
// session.
func Run(store Store, root, home string, dryRun bool) (Stats, error) {
	stats := Stats{DryRun: dryRun}
	entries, err := os.ReadDir(filepath.Join(root, "sessions"))
	if err != nil {
		return stats, err
	}
	for _, entry := range entries {
		id := entry.Name()
		m, err := archive.LoadManifest(root, id)
		if err != nil {
			continue
		}
		redactedPath := filepath.Join(archive.SessionDir(root, id), "redacted.jsonl")
		facts := FileFacts{}
		if info, err := os.Stat(redactedPath); err == nil {
			facts.RedactedExists = true
			facts.RedactedMtimeMs = float64(info.ModTime().UnixMilli())
		}
		if m.Source.Path != "" {
			if info, err := os.Stat(m.Source.Path); err == nil {
				facts.SourceMtimeMs = float64(info.ModTime().UnixMilli())
			}
		}
		eligibility := Eligible(m, facts)
		if !eligibility.OK {
			stats.Skipped = append(stats.Skipped, Skip{ID: id, Reason: eligibility.Reason})
			continue
		}
		if !dryRun {
			if err := store.Upload("sessions/"+id+"/redacted.jsonl", redactedPath); err != nil {
				return stats, err
			}
			shared, err := SharedManifest(m, home)
			if err != nil {
				return stats, err
			}
			if err := store.UploadData("sessions/"+id+"/manifest.json", shared); err != nil {
				return stats, err
			}
		}
		stats.Uploaded++
	}
	sort.Slice(stats.Skipped, func(i, j int) bool { return stats.Skipped[i].ID < stats.Skipped[j].ID })
	return stats, nil
}
