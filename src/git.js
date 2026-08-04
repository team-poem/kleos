import { execFileSync } from 'node:child_process';
import { existsSync } from 'node:fs';

const remoteCache = new Map();

// "git@github.com:org/repo.git" | "https://github.com/org/repo.git"
//   -> "github.com/org/repo"
export function normalizeRemote(url) {
  if (!url) return null;
  let m = url.match(/^git@([^:]+):(.+?)(?:\.git)?\/?$/);
  if (m) return `${m[1]}/${m[2]}`;
  m = url.match(/^(?:https?|ssh|git):\/\/(?:[^@/]+@)?([^/:]+)(?::\d+)?\/(.+?)(?:\.git)?\/?$/);
  if (m) return `${m[1]}/${m[2]}`;
  return null;
}

// Resolves a session cwd to a canonical repo id, or null when the directory
// is gone or has no remote. Results are cached per cwd for the process.
export function canonicalRepoId(cwd) {
  if (!cwd) return null;
  if (remoteCache.has(cwd)) return remoteCache.get(cwd);
  let id = null;
  if (existsSync(cwd)) {
    try {
      const url = execFileSync('git', ['-C', cwd, 'remote', 'get-url', 'origin'], {
        stdio: ['ignore', 'pipe', 'ignore'],
        timeout: 3000,
      }).toString().trim();
      id = normalizeRemote(url);
    } catch {
      id = null;
    }
  }
  remoteCache.set(cwd, id);
  return id;
}
