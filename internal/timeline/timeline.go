// Package timeline flattens transcript events into ordered display entries.
// Rendering (colors, truncation) belongs to the callers.
package timeline

import (
	"sort"

	"github.com/team-poem/kleos/internal/manifest"
	"github.com/team-poem/kleos/internal/transcript"
)

type Entry struct {
	Time  string
	Kind  string // "human" | "assistant" | "tool" | "commit"
	Label string
	Text  string
}

func summarizeToolInput(block map[string]any) string {
	input, _ := block["input"].(map[string]any)
	name, _ := block["name"].(string)
	if name == "Bash" {
		s, _ := input["command"].(string)
		return s
	}
	for _, key := range []string{"file_path", "notebook_path", "pattern"} {
		if s, _ := input[key].(string); s != "" {
			return s
		}
	}
	return ""
}

// Build returns human prompts, assistant text, optional tool calls, and
// commit markers, sorted by timestamp (ISO strings sort lexicographically).
func Build(events []transcript.Event, includeTools bool) []Entry {
	var entries []Entry
	for _, e := range events {
		if e.Bool("isSidechain") {
			continue
		}
		if e.IsHumanPrompt() {
			entries = append(entries, Entry{Time: e.Timestamp(), Kind: "human", Label: "user", Text: e.ContentString()})
			continue
		}
		if e.Type() != "assistant" {
			continue
		}
		model, _ := e.Message()["model"].(string)
		if model == "" {
			model = "assistant"
		}
		for _, block := range e.ContentBlocks() {
			switch block["type"] {
			case "text":
				if text, _ := block["text"].(string); text != "" {
					entries = append(entries, Entry{Time: e.Timestamp(), Kind: "assistant", Label: model, Text: text})
				}
			case "tool_use":
				if includeTools {
					name, _ := block["name"].(string)
					entries = append(entries, Entry{Time: e.Timestamp(), Kind: "tool", Label: name, Text: summarizeToolInput(block)})
				}
			}
		}
	}
	for _, c := range manifest.ExtractCommits(events) {
		ts := ""
		if c.Timestamp != nil {
			ts = *c.Timestamp
		}
		entries = append(entries, Entry{Time: ts, Kind: "commit", Label: "commit", Text: c.Sha})
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].Time == "" || entries[j].Time == "" {
			return false
		}
		return entries[i].Time < entries[j].Time
	})
	return entries
}
