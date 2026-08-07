// Package prlink owns pull-request identity: turning the pr-link evidence in
// a manifest (and whatever a human types) into one canonical reference, and
// rendering the comment that carries deep links back into the viewer.
//
// The comment is the payload of the whole product: it is the one place where
// somebody who never installed kleos meets the record.
package prlink

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/team-poem/kleos/pkg/manifest"
)

// Ref is a pull request: a canonical repo id plus a number. URL is carried
// when the evidence had one, and never takes part in identity.
type Ref struct {
	Repo   string // github.com/team-poem/kleos — may be empty when only a number is known
	Number string
	URL    string
}

func (r Ref) Key() string {
	if r.Repo == "" {
		return "#" + r.Number
	}
	return r.Repo + "#" + r.Number
}

func (r Ref) Slug() string { return strings.TrimPrefix(r.Repo, "github.com/") }

// ViewerPath is the /pr deep link. A ref with no repo — a bare number — gets
// the short form, which the viewer also serves.
func (r Ref) ViewerPath(base string) string {
	base = strings.TrimSuffix(base, "/")
	if r.Repo == "" {
		return base + "/pr/" + r.Number
	}
	return base + "/pr/" + r.Slug() + "/" + r.Number
}

var (
	prURLRe  = regexp.MustCompile(`^(?:https?://)?([^/\s]+)/([^/\s]+)/([^/\s]+)/pull/(\d+)`)
	prSlugRe = regexp.MustCompile(`^([^/\s#]+)/([^/\s#]+)#(\d+)$`)
	prNumRe  = regexp.MustCompile(`^#?(\d+)$`)
)

// ParseRef accepts what people actually paste: a PR url, owner/repo#12, or a
// bare number. A bare number leaves Repo empty — the caller resolves it
// against whatever repos it knows.
func ParseRef(input string) (Ref, bool) {
	s := strings.TrimSpace(input)
	if m := prURLRe.FindStringSubmatch(s); m != nil {
		return Ref{Repo: m[1] + "/" + m[2] + "/" + m[3], Number: m[4]}, true
	}
	if m := prSlugRe.FindStringSubmatch(s); m != nil {
		return Ref{Repo: "github.com/" + m[1] + "/" + m[2], Number: m[3]}, true
	}
	if m := prNumRe.FindStringSubmatch(s); m != nil {
		return Ref{Number: m[1]}, true
	}
	return Ref{}, false
}

// FromManifest derives the refs a session touched. The repo on the pr-link
// url wins over the session repo: a session can open a PR in a repo it is not
// checked out in.
func FromManifest(repo string, prs []manifest.PR) []Ref {
	var refs []Ref
	seen := map[string]bool{}
	for _, pr := range prs {
		ref := Ref{Repo: repo, Number: numberString(pr.Number)}
		if fromURL, ok := ParseRef(pr.URL); ok && fromURL.Repo != "" {
			ref = fromURL
		}
		ref.URL = pr.URL
		if ref.Number == "" || seen[ref.Key()] {
			continue
		}
		seen[ref.Key()] = true
		refs = append(refs, ref)
	}
	return refs
}

func numberString(value any) string {
	switch v := value.(type) {
	case string:
		if m := prNumRe.FindStringSubmatch(strings.TrimSpace(v)); m != nil {
			return m[1]
		}
	case float64:
		if v == float64(int64(v)) {
			return strconv.FormatInt(int64(v), 10)
		}
	case int:
		return strconv.Itoa(v)
	}
	return ""
}

// Session is one row of the comment: what a reviewer needs to decide whether
// to open the conversation.
type Session struct {
	ID       string
	Title    string
	Prompts  int
	Commits  []string // confirmed shas only — an inferred link is not worth a reviewer's click
	Date     string
	Inferred int
}

// Comment renders the PR comment body. It is deliberately plain markdown:
// GitHub, GitLab and a pasted Slack message all render it the same.
func Comment(viewerURL string, ref Ref, sessions []Session) string {
	base := strings.TrimSuffix(viewerURL, "/")
	var b strings.Builder
	fmt.Fprintf(&b, "**kleos** — agent sessions behind this PR\n\n")
	if len(sessions) == 0 {
		fmt.Fprintf(&b, "No indexed session links to %s yet.\n", ref.Key())
		return b.String()
	}
	for _, s := range sessions {
		title := s.Title
		if title == "" {
			title = "(untitled session)"
		}
		fmt.Fprintf(&b, "- [%s](%s/s/%s)\n", escapeMarkdown(title), base, s.ID)
		details := fmt.Sprintf("  %d prompts", s.Prompts)
		if s.Date != "" {
			details += " · " + s.Date
		}
		if s.Inferred > 0 {
			details += fmt.Sprintf(" · %d inferred commit(s)", s.Inferred)
		}
		b.WriteString(details + "\n")
		if len(s.Commits) > 0 {
			links := make([]string, 0, len(s.Commits))
			for _, sha := range s.Commits {
				links = append(links, fmt.Sprintf("[`%s`](%s/c/%s)", short(sha, 7), base, sha))
			}
			fmt.Fprintf(&b, "  commits: %s\n", strings.Join(links, " "))
		}
	}
	fmt.Fprintf(&b, "\n<sub>deeds vanish; the record endures — %s</sub>\n", ref.ViewerPath(base))
	return b.String()
}

// escapeMarkdown keeps a session title from breaking the list it sits in.
// Titles are user text; here they land in someone else's PR.
func escapeMarkdown(title string) string {
	replacer := strings.NewReplacer(
		"\n", " ", "\r", " ",
		"[", "\\[", "]", "\\]", "*", "\\*", "_", "\\_", "`", "\\`",
	)
	return strings.TrimSpace(replacer.Replace(title))
}

func short(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
