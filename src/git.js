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

// E2/E3 evidence source: commits authored by the local git user inside a time
// window, each with its Agent-Session trailers (spec §5). Any failure yields
// [] — inferred links are best-effort by design.
export function listUserCommits(cwd, sinceIso, untilIso) {
  if (!cwd || !sinceIso || !untilIso || !existsSync(cwd)) return [];
  try {
    const email = execFileSync('git', ['-C', cwd, 'config', 'user.email'], {
      stdio: ['ignore', 'pipe', 'ignore'],
      timeout: 3000,
    }).toString().trim();
    if (!email) return [];
    // %x1f separates sha from trailers, %x1e separates multiple trailer values.
    const out = execFileSync('git', [
      '-C', cwd, 'log', '--all',
      `--since=${sinceIso}`, `--until=${untilIso}`,
      `--author=${email}`,
      '--pretty=%H%x1f%(trailers:key=Agent-Session,valueonly,separator=%x1e)',
    ], { stdio: ['ignore', 'pipe', 'ignore'], timeout: 10000 }).toString();
    return out.split('\n').map((s) => s.trim()).filter(Boolean).map((line) => {
      const [sha, trailers = ''] = line.split('');
      return {
        sha,
        trailerSessions: trailers.split('').map((t) => t.trim()).filter(Boolean),
      };
    });
  } catch {
    return [];
  }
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
