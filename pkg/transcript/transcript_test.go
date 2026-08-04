package transcript

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadSurvivesGarbageLines(t *testing.T) {
	file := filepath.Join(t.TempDir(), "s.jsonl")
	content := "{\"type\":\"user\"}\nnot json at all\n\n{\"type\":\"assistant\"}\n"
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	events, badLines, err := Read(file)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || badLines != 1 {
		t.Fatalf("events=%d badLines=%d", len(events), badLines)
	}
}

func TestIsHumanPrompt(t *testing.T) {
	human := Event{"type": "user", "message": map[string]any{"content": "hello"}}
	toolResult := Event{"type": "user", "message": map[string]any{"content": []any{map[string]any{"type": "tool_result"}}}}
	sidechain := Event{"type": "user", "isSidechain": true, "message": map[string]any{"content": "x"}}
	meta := Event{"type": "user", "isMeta": true, "message": map[string]any{"content": "x"}}

	if !human.IsHumanPrompt() {
		t.Error("plain string content should be human")
	}
	for name, e := range map[string]Event{"toolResult": toolResult, "sidechain": sidechain, "meta": meta} {
		if e.IsHumanPrompt() {
			t.Errorf("%s should not be human", name)
		}
	}
}
