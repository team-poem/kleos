import { readdirSync, statSync, mkdirSync, writeFileSync, readFileSync, existsSync } from 'node:fs';
import { join, basename } from 'node:path';
import { homedir } from 'node:os';
import { readTranscript } from './transcript.js';
import { buildManifest } from './manifest.js';
import { canonicalRepoId, listUserCommits } from './git.js';
import { mergeCommits, gradeCandidate, isConfirmed } from './join.js';

export const DEFAULT_ARCHIVE_ROOT = join(homedir(), '.kleos', 'archive');
export const DEFAULT_TRANSCRIPTS_ROOT = join(homedir(), '.claude', 'projects');

export function listTranscriptFiles(root = DEFAULT_TRANSCRIPTS_ROOT) {
  if (!existsSync(root)) return [];
  const files = [];
  for (const project of readdirSync(root)) {
    const dir = join(root, project);
    let entries;
    try {
      entries = readdirSync(dir);
    } catch {
      continue; // not a directory or unreadable — skip, never abort the scan
    }
    for (const name of entries) {
      if (name.endsWith('.jsonl')) files.push(join(dir, name));
    }
  }
  return files.sort();
}

function loadIndex(archiveRoot) {
  const indexPath = join(archiveRoot, 'index.json');
  if (!existsSync(indexPath)) return { sessions: {}, commits: {} };
  try {
    return JSON.parse(readFileSync(indexPath, 'utf8'));
  } catch {
    return { sessions: {}, commits: {} }; // regenerable — rebuild on corruption
  }
}

export async function indexTranscripts({
  archiveRoot = DEFAULT_ARCHIVE_ROOT,
  transcriptsRoot = DEFAULT_TRANSCRIPTS_ROOT,
  all = false,
  log = () => {},
} = {}) {
  const files = listTranscriptFiles(transcriptsRoot);
  const index = all ? { sessions: {}, commits: {} } : loadIndex(archiveRoot);
  const stats = { scanned: files.length, indexed: 0, indexedIds: [], skipped: 0, badLines: 0, commits: 0, inferred: 0, errors: 0 };

  for (const file of files) {
    const sessionId = basename(file, '.jsonl');
    let mtimeMs;
    try {
      mtimeMs = statSync(file).mtimeMs;
    } catch {
      stats.errors += 1;
      continue;
    }
    const known = index.sessions[sessionId];
    if (!all && known && known.mtimeMs === mtimeMs) {
      stats.skipped += 1;
      continue;
    }
    try {
      const { events, badLines } = await readTranscript(file);
      stats.badLines += badLines;
      const manifest = buildManifest(events, {
        sessionId,
        sourcePath: file,
        resolveRepo: canonicalRepoId,
      });
      // E2/E3: commits by the local user in this session's window. A trailer
      // naming this session confirms; a foreign trailer excludes; the rest
      // join as inferred links (spec §5).
      const [since, until] = manifest.timeRange;
      const candidates = listUserCommits(manifest.cwd, since, until)
        .map((c) => ({ ...c, repo: manifest.repo.canonicalId, evidence: gradeCandidate(sessionId, c) }))
        .filter((c) => c.evidence !== null);
      manifest.commits = mergeCommits(manifest.commits, candidates);
      const sessionDir = join(archiveRoot, 'sessions', sessionId);
      mkdirSync(sessionDir, { recursive: true });
      writeFileSync(join(sessionDir, 'manifest.json'), `${JSON.stringify(manifest, null, 2)}\n`);
      index.sessions[sessionId] = {
        mtimeMs,
        title: manifest.title,
        repo: manifest.repo.canonicalId,
        branches: manifest.branches,
        timeRange: manifest.timeRange,
        commits: manifest.commits.filter(isConfirmed).length,
        inferredCommits: manifest.commits.filter((c) => !isConfirmed(c)).length,
        prs: manifest.prs.length,
        humanPrompts: manifest.counts.humanPrompts,
      };
      for (const commit of manifest.commits) {
        const entry = index.commits[commit.sha] ?? { sessions: [], repo: null, confirmed: false };
        if (!entry.sessions.includes(sessionId)) entry.sessions.push(sessionId);
        entry.repo = commit.repo ?? entry.repo;
        entry.confirmed = entry.confirmed || isConfirmed(commit);
        index.commits[commit.sha] = entry;
      }
      stats.commits += manifest.commits.filter(isConfirmed).length;
      stats.inferred += manifest.commits.filter((c) => !isConfirmed(c)).length;
      stats.indexed += 1;
      stats.indexedIds.push(sessionId);
      log(`indexed ${sessionId} (${manifest.commits.length} commits)`);
    } catch (err) {
      stats.errors += 1;
      log(`failed ${sessionId}: ${err.message}`);
    }
  }

  mkdirSync(archiveRoot, { recursive: true });
  index.generatedAt = new Date().toISOString();
  writeFileSync(join(archiveRoot, 'index.json'), `${JSON.stringify(index, null, 2)}\n`);
  return { index, stats };
}

export function findInIndex(index, query) {
  const q = query.toLowerCase();
  const sessionIds = Object.keys(index.sessions).filter((id) => id.toLowerCase().startsWith(q));
  if (sessionIds.length > 0) return { kind: 'session', sessionIds };
  const shas = Object.keys(index.commits).filter((sha) => sha.startsWith(q));
  if (shas.length > 0) {
    const ids = new Set(shas.flatMap((sha) => index.commits[sha].sessions ?? []));
    return {
      kind: 'commit',
      shas,
      repos: shas.map((sha) => index.commits[sha].repo),
      confirmed: shas.map((sha) => index.commits[sha].confirmed ?? false),
      sessionIds: [...ids],
    };
  }
  return { kind: 'none', sessionIds: [] };
}
