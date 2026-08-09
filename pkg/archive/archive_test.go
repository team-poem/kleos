package archive

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/team-poem/kleos/pkg/manifest"
	"github.com/team-poem/kleos/pkg/prlink"
)

func session(repo string, prs []manifest.PR, commits []manifest.Commit) *manifest.Manifest {
	return &manifest.Manifest{
		Repo:    manifest.RepoRef{CanonicalID: repo},
		PRs:     prs,
		Commits: commits,
	}
}

func TestIndexFromManifestsBuildsThePRReverseMap(t *testing.T) {
	idx := IndexFromManifests(map[string]*manifest.Manifest{
		"s1": session("github.com/team-poem/kleos",
			[]manifest.PR{{Number: float64(159), URL: "https://github.com/team-poem/kleos/pull/159"}},
			[]manifest.Commit{{Sha: "abc1234", Evidence: []string{"bash-output"}}}),
		// A second session on the same PR: both must be listed.
		"s2": session("github.com/team-poem/kleos",
			[]manifest.PR{{Number: "159", URL: ""}}, nil),
		"s3": session("github.com/team-poem/cairn",
			[]manifest.PR{{Number: float64(4), URL: ""}}, nil),
	})

	entry, ok := idx.PRs["github.com/team-poem/kleos#159"]
	if !ok {
		t.Fatalf("pr entry missing: %v", idx.PRs)
	}
	if len(entry.Sessions) != 2 {
		t.Errorf("sessions = %v, want s1 and s2", entry.Sessions)
	}
	if entry.URL != "https://github.com/team-poem/kleos/pull/159" {
		t.Errorf("url = %q — the evidence url should survive", entry.URL)
	}
	if len(idx.PRs) != 2 {
		t.Errorf("prs = %v, want two distinct pull requests", idx.PRs)
	}
}

func TestFindResolvesPullRequests(t *testing.T) {
	idx := IndexFromManifests(map[string]*manifest.Manifest{
		"s1": session("github.com/team-poem/kleos",
			[]manifest.PR{{Number: float64(159)}},
			[]manifest.Commit{{Sha: "abc1234", Evidence: []string{"bash-output"}}}),
	})

	for _, query := range []string{"#159", "team-poem/kleos#159", "https://github.com/team-poem/kleos/pull/159"} {
		found := idx.Find(query)
		if found.Kind != "pr" || len(found.SessionIDs) != 1 || found.SessionIDs[0] != "s1" {
			t.Errorf("Find(%q) = %+v, want the pr and s1", query, found)
		}
	}
	// With no commit claiming it, a bare number is a pull request.
	if found := idx.Find("159"); found.Kind != "pr" {
		t.Errorf("Find(\"159\") = %+v, want the pr", found)
	}

	// When a sha prefix and a PR number collide, the commit wins — shas are
	// what people paste most, and `#159` remains the unambiguous form.
	collides := IndexFromManifests(map[string]*manifest.Manifest{
		"s1": session("github.com/team-poem/kleos",
			[]manifest.PR{{Number: float64(159)}},
			[]manifest.Commit{{Sha: "1594db5188", Evidence: []string{"bash-output"}}}),
	})
	if found := collides.Find("159"); found.Kind != "commit" {
		t.Errorf("Find(\"159\") = %+v, want the commit", found)
	}
	if found := collides.Find("#159"); found.Kind != "pr" {
		t.Errorf("Find(\"#159\") = %+v, want the pr", found)
	}
	// A repo that has no such PR does not match another repo's.
	if found := idx.FindPR(prRef("github.com/other/repo", "159")); found.Kind != "none" {
		t.Errorf("cross-repo match: %+v", found)
	}
}

func TestLoadIndexToleratesAnIndexWithoutPRs(t *testing.T) {
	root := t.TempDir()
	legacy := `{"sessions":{"s1":{"title":"t"}},"commits":{},"generatedAt":"x"}`
	if err := os.WriteFile(filepath.Join(root, "index.json"), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	idx, err := LoadIndex(root)
	if err != nil {
		t.Fatal(err)
	}
	if idx.PRs == nil {
		t.Fatal("PRs map is nil — callers would panic on write")
	}
	if idx.WriterVersion != 0 {
		t.Fatalf("legacy writer version = %d, want 0", idx.WriterVersion)
	}
	if found := idx.Find("#1"); found.Kind != "none" {
		t.Errorf("found = %+v", found)
	}
}

func TestCheckIndexWriterCompatibility(t *testing.T) {
	root := t.TempDir()
	if err := CheckIndexWriterCompatibility(root); err != nil {
		t.Fatalf("missing index should be safe: %v", err)
	}

	current := `{"sessions":{},"commits":{},"writerVersion":1,"generatedAt":"x"}`
	if err := os.WriteFile(filepath.Join(root, "index.json"), []byte(current), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CheckIndexWriterCompatibility(root); err != nil {
		t.Fatalf("current writer rejected: %v", err)
	}

	legacy := `{"sessions":{},"commits":{},"generatedAt":"x"}`
	if err := os.WriteFile(filepath.Join(root, "index.json"), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	err := CheckIndexWriterCompatibility(root)
	if err == nil || !strings.Contains(err.Error(), "kleos index --all") {
		t.Fatalf("legacy writer error = %v, want recovery command", err)
	}
}

// The index is regenerable, but it still has to round-trip.
func TestIndexRoundTripsThroughJSON(t *testing.T) {
	idx := IndexFromManifests(map[string]*manifest.Manifest{
		"s1": session("github.com/team-poem/kleos", []manifest.PR{{Number: float64(7)}}, nil),
	})
	data, err := json.Marshal(idx)
	if err != nil {
		t.Fatal(err)
	}
	var back Index
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if back.PRs["github.com/team-poem/kleos#7"].Number != "7" {
		t.Errorf("round trip lost the pr: %s", data)
	}
}

func prRef(repo, number string) prlink.Ref {
	return prlink.Ref{Repo: repo, Number: number}
}
