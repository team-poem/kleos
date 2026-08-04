package gitx

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

const hookMarker = "kleos prepare-commit-msg hook"

// HookScript appends an Agent-Session trailer (spec E3) when a Claude Code
// session for the repository was active in the last 15 minutes.
const HookScript = `#!/bin/sh
# ` + hookMarker + ` — appends an Agent-Session trailer (spec E3).
case "$2" in merge|squash) exit 0;; esac
esc=$(pwd | sed 's/[/.]/-/g')
dir="$HOME/.claude/projects/$esc"
[ -d "$dir" ] || exit 0
latest=$(ls -t "$dir"/*.jsonl 2>/dev/null | head -1)
[ -n "$latest" ] || exit 0
find "$latest" -mmin -15 2>/dev/null | grep -q . || exit 0
sid=$(basename "$latest" .jsonl)
git interpret-trailers --in-place --if-exists doNothing \
  --trailer "Agent-Session: $sid" "$1"
`

type HookResult string

const (
	HookInstalled HookResult = "installed"
	HookForeign   HookResult = "foreign"
	HookNotARepo  HookResult = "not-a-repo"
)

// InstallHook writes the prepare-commit-msg hook, refusing to clobber a hook
// written by another tool.
func InstallHook(cwd string) HookResult {
	gitDir, ok := run(cwd, 3*time.Second, "rev-parse", "--git-dir")
	if !ok {
		return HookNotARepo
	}
	hooksDir := filepath.Join(cwd, gitDir, "hooks")
	hookPath := filepath.Join(hooksDir, "prepare-commit-msg")
	if existing, err := os.ReadFile(hookPath); err == nil && !strings.Contains(string(existing), hookMarker) {
		return HookForeign
	}
	if err := os.MkdirAll(hooksDir, 0o755); err != nil {
		return HookNotARepo
	}
	if err := os.WriteFile(hookPath, []byte(HookScript), 0o755); err != nil {
		return HookNotARepo
	}
	return HookInstalled
}
