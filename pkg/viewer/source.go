package viewer

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/team-poem/kleos/pkg/archive"
	"github.com/team-poem/kleos/pkg/manifest"
	"github.com/team-poem/kleos/pkg/syncer"
	"github.com/team-poem/kleos/pkg/transcript"
)

// ErrUnavailable means the session is known but its conversation cannot be
// read here — the local archive keeps only a pointer to the original
// transcript, which lives on the machine that produced it.
var ErrUnavailable = errors.New("conversation not available on this machine")

// Source is what the viewer renders. Local is your own archive; Store is a
// team store, where the conversation is the redacted copy and nothing else
// was ever uploaded.
type Source interface {
	Label() string
	Index() (*archive.Index, error)
	Manifest(sessionID string) (*manifest.Manifest, error)
	Events(sessionID string) ([]transcript.Event, error)
}

type localSource struct{ root string }

// Local serves the archive on this machine, including the original
// (unredacted) transcripts.
func Local(root string) Source { return localSource{root: root} }

func (s localSource) Label() string { return "local archive" }

func (s localSource) Index() (*archive.Index, error) { return archive.LoadIndex(s.root) }

func (s localSource) Manifest(sessionID string) (*manifest.Manifest, error) {
	return archive.LoadManifest(s.root, sessionID)
}

func (s localSource) Events(sessionID string) ([]transcript.Event, error) {
	m, err := archive.LoadManifest(s.root, sessionID)
	if err != nil {
		return nil, err
	}
	if m.Source.Path == "" {
		return nil, ErrUnavailable
	}
	if _, err := os.Stat(m.Source.Path); err != nil {
		return nil, ErrUnavailable
	}
	events, _, err := transcript.Read(m.Source.Path)
	return events, err
}

// storeSource reads a team store through the StoreBackend port. A store holds
// no index.json — only per-session shared manifests — so the index is
// rebuilt in memory and cached briefly: a list page over an object store is
// one LIST plus one GET per session.
type storeSource struct {
	store syncer.Store
	label string
	ttl   time.Duration

	mu       sync.Mutex
	cached   *archive.Index
	cachedAt time.Time
	now      func() time.Time
}

// FromStore serves sessions that teammates have synced. Label is shown in the
// header so nobody mistakes a team archive for their own.
func FromStore(store syncer.Store, label string) Source {
	return &storeSource{store: store, label: label, ttl: 30 * time.Second, now: time.Now}
}

func (s *storeSource) Label() string { return "team store · " + s.label }

func (s *storeSource) Index() (*archive.Index, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cached != nil && s.now().Sub(s.cachedAt) < s.ttl {
		return s.cached, nil
	}
	keys, err := s.store.List("sessions/")
	if err != nil {
		return nil, err
	}
	manifests := map[string]*manifest.Manifest{}
	for _, key := range keys {
		id, ok := manifestSessionID(key)
		if !ok {
			continue
		}
		m, err := s.Manifest(id)
		if err != nil {
			continue // one unreadable manifest must not blank the whole list
		}
		manifests[id] = m
	}
	s.cached = archive.IndexFromManifests(manifests)
	s.cachedAt = s.now()
	return s.cached, nil
}

// manifestSessionID recognises sessions/<id>/manifest.json and nothing else,
// so unrelated objects in the bucket are ignored.
func manifestSessionID(key string) (string, bool) {
	parts := strings.Split(key, "/")
	if len(parts) != 3 || parts[0] != "sessions" || parts[2] != "manifest.json" || parts[1] == "" {
		return "", false
	}
	return parts[1], true
}

func (s *storeSource) Manifest(sessionID string) (*manifest.Manifest, error) {
	data, err := s.store.Get("sessions/" + sessionID + "/manifest.json")
	if err != nil {
		return nil, err
	}
	var m manifest.Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("manifest for %s is unreadable: %w", sessionID, err)
	}
	return &m, nil
}

func (s *storeSource) Events(sessionID string) ([]transcript.Event, error) {
	data, err := s.store.Get("sessions/" + sessionID + "/redacted.jsonl")
	if errors.Is(err, syncer.ErrNotFound) {
		return nil, ErrUnavailable
	}
	if err != nil {
		return nil, err
	}
	events, _, err := transcript.ReadFrom(bytes.NewReader(data))
	return events, err
}
