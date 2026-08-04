package redact

import (
	"strings"
	"testing"

	"github.com/team-poem/kleos/internal/transcript"
)

// Synthetic secrets only — shapes match real formats, values are fake.

func TestStringMasksKnownPatterns(t *testing.T) {
	hits := Hits{}
	out := String(
		"key sk-abcdefghijklmnop1234 gh ghp_ABCDEFGHIJKLMNOPQRST12 aws AKIAABCDEFGHIJKLMNOP "+
			"jwt eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.abcdef123", "", hits)
	for _, want := range []string{"[REDACTED:api-key]", "[REDACTED:github-token]", "[REDACTED:aws-key]", "[REDACTED:jwt]"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in %q", want, out)
		}
	}
	if hits.Total() != 4 {
		t.Errorf("hits = %v", hits)
	}
}

func TestAssignmentKeepsKeyMasksValue(t *testing.T) {
	hits := Hits{}
	out := String(`DB_PASSWORD=hunter2secret and token: "abc123def"`, "", hits)
	if !strings.Contains(out, "DB_PASSWORD=[REDACTED:credential]") {
		t.Errorf("prefixed key not handled: %q", out)
	}
	if !strings.Contains(out, "token: [REDACTED:credential]") {
		t.Errorf("quoted value not handled: %q", out)
	}
}

func TestHomePathBecomesTilde(t *testing.T) {
	hits := Hits{}
	out := String("read /Users/kang/lunch/a.txt", "/Users/kang", hits)
	if out != "read ~/lunch/a.txt" || hits["home-path"] != 1 {
		t.Errorf("out=%q hits=%v", out, hits)
	}
}

func TestSensitiveFileResultsFullyMasked(t *testing.T) {
	events := []transcript.Event{
		{"type": "assistant", "message": map[string]any{"content": []any{map[string]any{
			"type": "tool_use", "id": "r1", "name": "Read",
			"input": map[string]any{"file_path": "/app/.env.production"},
		}}}},
		{"type": "user", "message": map[string]any{"content": []any{map[string]any{
			"type": "tool_result", "tool_use_id": "r1", "content": "SECRET_UNKNOWN_FORMAT abcxyz",
		}}}},
	}
	redacted, hits := Events(events, "")
	content := redacted[1].ContentBlocks()[0]["content"]
	if content != "[REDACTED:sensitive-file]" || hits["sensitive-file"] != 1 {
		t.Errorf("content=%v hits=%v", content, hits)
	}
}

func TestCredentialNamedKeysMasked(t *testing.T) {
	events := []transcript.Event{
		{"type": "x", "config": map[string]any{"apiKey": "plainvalue123", "note": "safe"}},
	}
	redacted, hits := Events(events, "")
	config := redacted[0]["config"].(map[string]any)
	if config["apiKey"] != "[REDACTED:credential]" || config["note"] != "safe" {
		t.Errorf("config = %v", config)
	}
	if hits["credential"] < 1 {
		t.Errorf("hits = %v", hits)
	}
}

func TestPathKeysMasked(t *testing.T) {
	events := []transcript.Event{
		{"type": "x", "trackedFileBackups": map[string]any{"/home/u/f.txt": "id1"}},
	}
	redacted, _ := Events(events, "/home/u")
	backups := redacted[0]["trackedFileBackups"].(map[string]any)
	if _, ok := backups["~/f.txt"]; !ok {
		t.Errorf("backups = %v", backups)
	}
}

func TestAuditIgnoresArtifactsCatchesResidue(t *testing.T) {
	// "PASSWORD=" followed by a newline is not a secret value
	clean := AuditEvents([]transcript.Event{{"text": "GMAIL_APP_PASSWORD=\n28 more text"}})
	if len(clean) != 0 {
		t.Errorf("false positive: %v", clean)
	}
	dirty := AuditEvents([]transcript.Event{{"text": "leaked sk-abcdefghijklmnop1234"}})
	if dirty["api-key"] < 1 {
		t.Errorf("missed residue: %v", dirty)
	}
	// redaction output audits clean
	hits := Hits{}
	redacted := String("sk-abcdefghijklmnop1234 PASSWORD=hunter2secret", "", hits)
	if residual := AuditEvents([]transcript.Event{{"text": redacted}}); len(residual) != 0 {
		t.Errorf("redacted text still dirty: %v", residual)
	}
}
