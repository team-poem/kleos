package prlink

import (
	"strings"
	"testing"

	"github.com/team-poem/kleos/pkg/manifest"
)

func TestParseRefAcceptsWhatPeoplePaste(t *testing.T) {
	cases := []struct {
		in         string
		repo, num  string
		shouldPass bool
	}{
		{"https://github.com/team-poem/kleos/pull/159", "github.com/team-poem/kleos", "159", true},
		{"github.com/team-poem/kleos/pull/159", "github.com/team-poem/kleos", "159", true},
		{"https://gitlab.example.com/org/proj/pull/7", "gitlab.example.com/org/proj", "7", true},
		{"team-poem/kleos#159", "github.com/team-poem/kleos", "159", true},
		{"#159", "", "159", true},
		{"159", "", "159", true},
		{"", "", "", false},
		{"not a pr", "", "", false},
		{"abc1234", "", "", false},
	}
	for _, c := range cases {
		ref, ok := ParseRef(c.in)
		if ok != c.shouldPass {
			t.Errorf("ParseRef(%q) ok = %v, want %v", c.in, ok, c.shouldPass)
			continue
		}
		if ok && (ref.Repo != c.repo || ref.Number != c.num) {
			t.Errorf("ParseRef(%q) = %+v, want repo=%q num=%q", c.in, ref, c.repo, c.num)
		}
	}
}

func TestKeyAndSlug(t *testing.T) {
	ref := Ref{Repo: "github.com/team-poem/kleos", Number: "159"}
	if ref.Key() != "github.com/team-poem/kleos#159" {
		t.Errorf("key = %s", ref.Key())
	}
	if ref.Slug() != "team-poem/kleos" {
		t.Errorf("slug = %s", ref.Slug())
	}
	if bare := (Ref{Number: "7"}).Key(); bare != "#7" {
		t.Errorf("bare key = %s", bare)
	}
}

func TestFromManifestPrefersTheURLRepoAndDedupes(t *testing.T) {
	prs := []manifest.PR{
		{Number: float64(159), URL: "https://github.com/team-poem/kleos/pull/159"},
		{Number: "159", URL: "https://github.com/team-poem/kleos/pull/159"}, // same PR, other shape
		{Number: float64(4), URL: ""},                                       // number only — session repo applies
		{Number: nil, URL: "https://github.com/other/repo/pull/12"},         // number only in the url
		{Number: nil, URL: ""},                                              // no evidence at all — dropped
	}
	refs := FromManifest("github.com/team-poem/cairn", prs)
	var keys []string
	for _, ref := range refs {
		keys = append(keys, ref.Key())
	}
	want := []string{
		"github.com/team-poem/kleos#159",
		"github.com/team-poem/cairn#4",
		"github.com/other/repo#12",
	}
	if strings.Join(keys, ",") != strings.Join(want, ",") {
		t.Errorf("refs = %v, want %v", keys, want)
	}
}

func TestCommentCarriesDeepLinks(t *testing.T) {
	ref := Ref{Repo: "github.com/team-poem/kleos", Number: "159"}
	body := Comment("https://kleos.internal/", ref, prSession())

	for _, want := range []string{
		"(https://kleos.internal/s/s1)",
		"[`4db5188`](https://kleos.internal/c/4db5188abc)",
		"https://kleos.internal/pr/team-poem/kleos/159",
		"28 prompts",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("comment missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "https://kleos.internal//") {
		t.Error("trailing slash in the viewer url produced a double slash")
	}
}

func prSession() []Session {
	return []Session{{
		ID: "s1", Title: "fix the join", Prompts: 28,
		Commits: []string{"4db5188abc"}, Date: "2026-08-07", Inferred: 2,
	}}
}

// A session title is user text that lands in someone else's pull request.
func TestCommentEscapesTitles(t *testing.T) {
	sessions := []Session{{ID: "s1", Title: "add [link](http://evil) and *bold*\nsecond line", Prompts: 1}}
	body := Comment("http://127.0.0.1:4747", Ref{Number: "1"}, sessions)
	if strings.Contains(body, "[link](http://evil)") {
		t.Errorf("title markdown not escaped:\n%s", body)
	}
	if strings.Contains(body, "\nsecond line") {
		t.Errorf("title newline broke out of its list item:\n%s", body)
	}
	// A bare number still gets a working deep link, not /pr//1.
	if !strings.Contains(body, "http://127.0.0.1:4747/pr/1<") {
		t.Errorf("bare-number deep link is malformed:\n%s", body)
	}
}

func TestCommentSaysSoWhenNothingLinks(t *testing.T) {
	body := Comment("http://x", Ref{Repo: "github.com/o/r", Number: "9"}, nil)
	if !strings.Contains(body, "No indexed session") {
		t.Errorf("body = %s", body)
	}
}
