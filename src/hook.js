import { readFileSync, writeFileSync, existsSync, mkdirSync, chmodSync } from 'node:fs';
import { join } from 'node:path';
import { execFileSync } from 'node:child_process';

const MARKER = 'kleos prepare-commit-msg hook';

// E3 evidence writer: appends an Agent-Session trailer when a Claude Code
// session for this repository was active in the last 15 minutes. The newest
// transcript mtime is the best offline signal of "who is committing right now".
export const HOOK_SCRIPT = `#!/bin/sh
# ${MARKER} — appends an Agent-Session trailer (spec E3).
case "$2" in merge|squash) exit 0;; esac
esc=$(pwd | sed 's/[/.]/-/g')
dir="$HOME/.claude/projects/$esc"
[ -d "$dir" ] || exit 0
latest=$(ls -t "$dir"/*.jsonl 2>/dev/null | head -1)
[ -n "$latest" ] || exit 0
find "$latest" -mmin -15 2>/dev/null | grep -q . || exit 0
sid=$(basename "$latest" .jsonl)
git interpret-trailers --in-place --if-exists doNothing \\
  --trailer "Agent-Session: $sid" "$1"
`;

// Returns 'installed' | 'foreign' | 'not-a-repo'. Never clobbers a hook we
// did not write.
export function installHook(cwd) {
  let gitDir;
  try {
    gitDir = execFileSync('git', ['-C', cwd, 'rev-parse', '--git-dir'], {
      stdio: ['ignore', 'pipe', 'ignore'],
      timeout: 3000,
    }).toString().trim();
  } catch {
    return 'not-a-repo';
  }
  const hooksDir = join(cwd, gitDir, 'hooks');
  const hookPath = join(hooksDir, 'prepare-commit-msg');
  if (existsSync(hookPath) && !readFileSync(hookPath, 'utf8').includes(MARKER)) {
    return 'foreign';
  }
  mkdirSync(hooksDir, { recursive: true });
  writeFileSync(hookPath, HOOK_SCRIPT);
  chmodSync(hookPath, 0o755);
  return 'installed';
}
