package timeline

import (
	"testing"

	"github.com/team-poem/kleos/internal/transcript"
)

var events = []transcript.Event{
	{"type": "user", "timestamp": "2026-08-04T01:00:00Z", "message": map[string]any{"content": "fix the bug"}},
	{"type": "assistant", "timestamp": "2026-08-04T01:01:00Z", "message": map[string]any{
		"model": "claude-fable-5",
		"content": []any{
			map[string]any{"type": "text", "text": "Found it."},
			map[string]any{"type": "tool_use", "id": "t1", "name": "Bash",
				"input": map[string]any{"command": "git commit -am fix"}},
		},
	}},
	{"type": "user", "timestamp": "2026-08-04T01:02:00Z", "message": map[string]any{
		"content": []any{map[string]any{"type": "tool_result", "tool_use_id": "t1", "content": "[main abc1234] fix"}},
	}},
	{"type": "user", "isSidechain": true, "timestamp": "2026-08-04T01:03:00Z",
		"message": map[string]any{"content": "subagent noise"}},
}

func kinds(entries []Entry) []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.Kind
	}
	return out
}

func TestBuildDefaultExcludesTools(t *testing.T) {
	entries := Build(events, false)
	want := []string{"human", "assistant", "commit"}
	got := kinds(entries)
	if len(got) != len(want) {
		t.Fatalf("kinds = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("kinds = %v, want %v", got, want)
		}
	}
	last := entries[len(entries)-1]
	if last.Text != "abc1234" || last.Time != "2026-08-04T01:02:00Z" {
		t.Errorf("commit entry = %+v", last)
	}
}

func TestBuildWithToolsInTimestampOrder(t *testing.T) {
	entries := Build(events, true)
	got := kinds(entries)
	want := []string{"human", "assistant", "tool", "commit"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("kinds = %v, want %v", got, want)
		}
	}
	if entries[2].Label != "Bash" || entries[2].Text != "git commit -am fix" {
		t.Errorf("tool entry = %+v", entries[2])
	}
}
