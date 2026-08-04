// Package manifest derives per-session metadata from transcript events.
// Extractors are pure; the JSON shape stays byte-compatible with schema v1
// archives written by earlier releases.
package manifest

import (
	"regexp"
	"sort"
	"strings"

	"github.com/team-poem/kleos/internal/transcript"
)

type Commit struct {
	Sha       string   `json:"sha"`
	Evidence  []string `json:"evidence"`
	Timestamp *string  `json:"timestamp"`
	Repo      string   `json:"repo,omitempty"`
	// Cwd is join-time state, not part of the shared schema.
	Cwd string `json:"-"`
}

type PR struct {
	Number any    `json:"number"`
	URL    string `json:"url"`
}

type Manifest struct {
	SchemaVersion   int       `json:"schemaVersion"`
	SessionID       string    `json:"sessionId"`
	Title           string    `json:"title"`
	Repo            RepoRef   `json:"repo"`
	Cwd             string    `json:"cwd"`
	Branches        []string  `json:"branches"`
	TimeRange       [2]string `json:"timeRange"`
	Models          []string  `json:"models"`
	Usage           Usage     `json:"usage"`
	Commits         []Commit  `json:"commits"`
	PRs             []PR      `json:"prs"`
	FilesTouched    []string  `json:"filesTouched"`
	Counts          Counts    `json:"counts"`
	HarnessVersions []string  `json:"harnessVersions"`
	Source          Source    `json:"source"`
	Redaction       Redaction `json:"redaction"`
}

type RepoRef struct {
	CanonicalID string  `json:"canonicalId"`
	Subpath     *string `json:"subpath"`
}

type Usage struct {
	InputTokens  int64 `json:"inputTokens"`
	OutputTokens int64 `json:"outputTokens"`
}

type Counts struct {
	HumanPrompts   int `json:"humanPrompts"`
	ToolCalls      int `json:"toolCalls"`
	SubagentEvents int `json:"subagentEvents"`
}

type Source struct {
	Path string `json:"path"`
}

type Redaction struct {
	Applied      bool `json:"applied"`
	RulesVersion *int `json:"rulesVersion"`
	Hits         int  `json:"hits"`
}

var (
	gitCommitCmdRe = regexp.MustCompile(`\bgit\b[^\n]*\bcommit\b`)
	commitEchoRe   = regexp.MustCompile(`\[[^\[\]\n]*?\b([0-9a-f]{7,40})\]`)
	cdPrefixRe     = regexp.MustCompile(`(?:^|&&|;|\|\|)\s*cd\s+("([^"]+)"|'([^']+)'|[^\s;&|]+)`)
)

// EffectiveCommandCwd resolves the first `cd <path>` in a shell command; the
// event cwd is the harness working directory and lies for "cd X && git
// commit" patterns.
func EffectiveCommandCwd(command, eventCwd string) string {
	m := cdPrefixRe.FindStringSubmatch(command)
	if m == nil {
		return eventCwd
	}
	dir := m[1]
	switch {
	case m[2] != "":
		dir = m[2]
	case m[3] != "":
		dir = m[3]
	}
	if !strings.HasPrefix(dir, "/") && !strings.HasPrefix(dir, "~") && eventCwd != "" {
		return eventCwd + "/" + dir
	}
	return dir
}

// ExtractCommits collects E1 evidence: a Bash tool_use running `git commit`
// paired with the "[branch sha] subject" echo in its tool_result.
func ExtractCommits(events []transcript.Event) []Commit {
	type use struct{ cwd string }
	uses := map[string]use{}
	for _, e := range events {
		if e.Type() != "assistant" {
			continue
		}
		for _, block := range e.ContentBlocks() {
			if block["type"] != "tool_use" || block["name"] != "Bash" {
				continue
			}
			input, _ := block["input"].(map[string]any)
			command, _ := input["command"].(string)
			if !gitCommitCmdRe.MatchString(command) {
				continue
			}
			if id, ok := block["id"].(string); ok {
				uses[id] = use{cwd: EffectiveCommandCwd(command, e.Str("cwd"))}
			}
		}
	}

	var commits []Commit
	seen := map[string]bool{}
	for _, e := range events {
		if e.Type() != "user" {
			continue
		}
		for _, block := range e.ContentBlocks() {
			if block["type"] != "tool_result" {
				continue
			}
			id, _ := block["tool_use_id"].(string)
			u, ok := uses[id]
			if !ok {
				continue
			}
			text := transcript.ToolResultText(block["content"])
			for _, m := range commitEchoRe.FindAllStringSubmatch(text, -1) {
				sha := m[1]
				if seen[sha] {
					continue
				}
				seen[sha] = true
				ts := e.Timestamp()
				var tsp *string
				if ts != "" {
					tsp = &ts
				}
				commits = append(commits, Commit{Sha: sha, Evidence: []string{"bash-output"}, Timestamp: tsp, Cwd: u.cwd})
			}
		}
	}
	return commits
}

func extractTitle(events []transcript.Event) string {
	for _, e := range events {
		switch e.Type() {
		case "ai-title":
			if t := e.Str("aiTitle"); t != "" {
				return t
			}
			if t := e.Str("title"); t != "" {
				return t
			}
		case "summary":
			if t := e.Str("summary"); t != "" {
				return t
			}
		}
	}
	return ""
}

func extractPRs(events []transcript.Event) []PR {
	prs := []PR{}
	seen := map[string]bool{}
	for _, e := range events {
		if e.Type() != "pr-link" {
			continue
		}
		url := firstString(e["url"], e["prUrl"])
		number := firstNonNil(e["number"], e["prNumber"])
		key := url
		if key == "" {
			if s, ok := number.(string); ok {
				key = s
			}
		}
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		prs = append(prs, PR{Number: number, URL: url})
	}
	return prs
}

var editTools = map[string]bool{"Edit": true, "Write": true, "MultiEdit": true, "NotebookEdit": true}

func extractFilesTouched(events []transcript.Event) []string {
	set := map[string]bool{}
	for _, e := range events {
		if e.Type() != "assistant" {
			continue
		}
		for _, block := range e.ContentBlocks() {
			name, _ := block["name"].(string)
			if block["type"] != "tool_use" || !editTools[name] {
				continue
			}
			input, _ := block["input"].(map[string]any)
			path := firstString(input["file_path"], input["notebook_path"])
			if path == "" {
				continue
			}
			if cwd := e.Str("cwd"); cwd != "" && strings.HasPrefix(path, cwd+"/") {
				path = path[len(cwd)+1:]
			}
			set[path] = true
		}
	}
	return sortedKeys(set)
}

// Build derives a schema v1 manifest. resolveRepo maps a cwd to a canonical
// repo id; commits get per-commit attribution with the session repo as
// fallback.
func Build(events []transcript.Event, sessionID, sourcePath string, resolveRepo func(string) string) Manifest {
	branches := map[string]bool{}
	models := map[string]bool{}
	versions := map[string]bool{}
	cwdCounts := map[string]int{}
	var usage Usage
	var counts Counts
	var tMin, tMax string

	for _, e := range events {
		if b := e.Str("gitBranch"); b != "" {
			branches[b] = true
		}
		if v := e.Str("version"); v != "" {
			versions[v] = true
		}
		if e.Bool("isSidechain") {
			counts.SubagentEvents++
		}
		if cwd := e.Str("cwd"); cwd != "" {
			cwdCounts[cwd]++
		}
		if ts := e.Timestamp(); ts != "" {
			if tMin == "" || ts < tMin {
				tMin = ts
			}
			if ts > tMax {
				tMax = ts
			}
		}
		if e.IsHumanPrompt() {
			counts.HumanPrompts++
		}
		if e.Type() == "assistant" {
			m := e.Message()
			if model, _ := m["model"].(string); model != "" {
				models[model] = true
			}
			if u, ok := m["usage"].(map[string]any); ok {
				usage.InputTokens += asInt64(u["input_tokens"])
				usage.OutputTokens += asInt64(u["output_tokens"])
			}
			for _, block := range e.ContentBlocks() {
				if block["type"] == "tool_use" {
					counts.ToolCalls++
				}
			}
		}
	}

	// The most frequent cwd stands in for the session repo (spec 4-4):
	// worktrees converge through the canonical id.
	mainCwd := ""
	best := 0
	for cwd, n := range cwdCounts {
		if n > best || (n == best && cwd < mainCwd) {
			mainCwd, best = cwd, n
		}
	}
	canonical := ""
	if resolveRepo != nil {
		canonical = resolveRepo(mainCwd)
	}

	commits := ExtractCommits(events)
	for i := range commits {
		repo := ""
		if resolveRepo != nil {
			repo = resolveRepo(commits[i].Cwd)
		}
		if repo == "" {
			repo = canonical
		}
		commits[i].Repo = repo
	}

	return Manifest{
		SchemaVersion:   1,
		SessionID:       sessionID,
		Title:           extractTitle(events),
		Repo:            RepoRef{CanonicalID: canonical},
		Cwd:             mainCwd,
		Branches:        sortedKeys(branches),
		TimeRange:       [2]string{tMin, tMax},
		Models:          sortedKeys(models),
		Usage:           usage,
		Commits:         commits,
		PRs:             extractPRs(events),
		FilesTouched:    extractFilesTouched(events),
		Counts:          counts,
		HarnessVersions: sortedKeys(versions),
		Source:          Source{Path: sourcePath},
	}
}

func sortedKeys(set map[string]bool) []string {
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func firstString(candidates ...any) string {
	for _, c := range candidates {
		if s, ok := c.(string); ok && s != "" {
			return s
		}
	}
	return ""
}

func firstNonNil(candidates ...any) any {
	for _, c := range candidates {
		if c != nil {
			return c
		}
	}
	return nil
}

func asInt64(v any) int64 {
	if f, ok := v.(float64); ok {
		return int64(f)
	}
	return 0
}
