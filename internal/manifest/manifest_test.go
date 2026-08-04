package manifest

import (
	"reflect"
	"testing"

	"github.com/team-poem/kleos/internal/transcript"
)

func bashCommit(id, command string) transcript.Event {
	return transcript.Event{
		"type": "assistant", "timestamp": "2026-08-04T05:00:00Z", "gitBranch": "main",
		"message": map[string]any{
			"model": "claude-fable-5",
			"usage": map[string]any{"input_tokens": float64(100), "output_tokens": float64(20)},
			"content": []any{map[string]any{
				"type": "tool_use", "id": id, "name": "Bash",
				"input": map[string]any{"command": command},
			}},
		},
	}
}

func toolResult(id, text string) transcript.Event {
	return transcript.Event{
		"type": "user",
		"message": map[string]any{"content": []any{map[string]any{
			"type": "tool_result", "tool_use_id": id,
			"content": []any{map[string]any{"type": "text", "text": text}},
		}}},
	}
}

func TestExtractCommitsPairsToolUseWithResult(t *testing.T) {
	events := []transcript.Event{
		bashCommit("t1", `git commit -m "feat: x"`),
		toolResult("t1", "[main 4db5188] feat: x\n 3 files changed"),
		bashCommit("t2", "git status"), // not a commit — must be ignored
		toolResult("t2", "[main deadbee] should not appear"),
	}
	commits := ExtractCommits(events)
	if len(commits) != 1 || commits[0].Sha != "4db5188" {
		t.Fatalf("commits = %+v", commits)
	}
	if !reflect.DeepEqual(commits[0].Evidence, []string{"bash-output"}) {
		t.Fatalf("evidence = %v", commits[0].Evidence)
	}
}

func TestEffectiveCommandCwd(t *testing.T) {
	cases := []struct{ command, eventCwd, want string }{
		{"git commit -m x", "/home/a", "/home/a"},
		{"cd /other/repo && git commit -m x", "/home/a", "/other/repo"},
		{"cd sub && git commit", "/home/a", "/home/a/sub"},
		{`cd "/with space/r" && git commit`, "/home/a", "/with space/r"},
	}
	for _, c := range cases {
		if got := EffectiveCommandCwd(c.command, c.eventCwd); got != c.want {
			t.Errorf("EffectiveCommandCwd(%q) = %q, want %q", c.command, got, c.want)
		}
	}
}

func TestBuildAggregatesAndAttributesPerCommit(t *testing.T) {
	events := []transcript.Event{
		{"type": "ai-title", "aiTitle": "fix the loop"},
		{"type": "mystery-event", "foo": float64(1)}, // unknown type — passthrough
		{"type": "user", "timestamp": "2026-08-04T04:00:00Z", "cwd": "/home/main-repo",
			"message": map[string]any{"content": "do it"}},
		func() transcript.Event {
			e := bashCommit("t1", "cd /home/other-repo && git commit -am wip")
			e["cwd"] = "/home/main-repo"
			return e
		}(),
		toolResult("t1", "[feat/x abc1234] wip"),
		{"type": "assistant", "timestamp": "2026-08-04T06:00:00Z", "cwd": "/home/main-repo",
			"message": map[string]any{
				"model": "claude-fable-5",
				"content": []any{map[string]any{
					"type": "tool_use", "id": "t9", "name": "Edit",
					"input": map[string]any{"file_path": "/home/main-repo/src/a.js"},
				}},
			}},
	}
	repoByCwd := map[string]string{
		"/home/main-repo":  "github.com/t/main",
		"/home/other-repo": "github.com/t/other",
	}
	m := Build(events, "s1", "/src/path", func(cwd string) string { return repoByCwd[cwd] })

	if m.Title != "fix the loop" {
		t.Errorf("title = %q", m.Title)
	}
	if m.Repo.CanonicalID != "github.com/t/main" {
		t.Errorf("session repo = %q", m.Repo.CanonicalID)
	}
	if len(m.Commits) != 1 || m.Commits[0].Repo != "github.com/t/other" {
		t.Errorf("per-commit attribution failed: %+v", m.Commits)
	}
	if !reflect.DeepEqual(m.FilesTouched, []string{"src/a.js"}) {
		t.Errorf("filesTouched = %v", m.FilesTouched)
	}
	if m.Counts.HumanPrompts != 1 || m.Counts.ToolCalls != 2 {
		t.Errorf("counts = %+v", m.Counts)
	}
	if m.TimeRange[0] != "2026-08-04T04:00:00Z" || m.TimeRange[1] != "2026-08-04T06:00:00Z" {
		t.Errorf("timeRange = %v", m.TimeRange)
	}
}
