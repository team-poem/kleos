import { readdirSync, readFileSync, writeFileSync, existsSync } from 'node:fs';
import { join } from 'node:path';
import { homedir } from 'node:os';
import { readTranscript } from './transcript.js';
import { redactEvents, auditEvents, RULES_VERSION } from './redact.js';
import { DEFAULT_ARCHIVE_ROOT } from './indexer.js';

function sessionDirs(archiveRoot) {
  const root = join(archiveRoot, 'sessions');
  if (!existsSync(root)) return [];
  return readdirSync(root).map((id) => ({ id, dir: join(root, id) }));
}

export async function redactSessions({ archiveRoot = DEFAULT_ARCHIVE_ROOT, only = null, log = () => {} } = {}) {
  const stats = { sessions: 0, skippedNoSource: 0, hits: {} };
  for (const { id, dir } of sessionDirs(archiveRoot)) {
    if (only && !only.has(id)) continue;
    const manifestPath = join(dir, 'manifest.json');
    if (!existsSync(manifestPath)) continue;
    const manifest = JSON.parse(readFileSync(manifestPath, 'utf8'));
    const source = manifest.source?.path;
    if (!source || !existsSync(source)) {
      stats.skippedNoSource += 1;
      continue;
    }
    const { events } = await readTranscript(source);
    const { events: redacted, hits, rulesVersion } = redactEvents(events, { home: homedir() });
    const lines = redacted.map((e) => JSON.stringify(e)).join('\n');
    writeFileSync(join(dir, 'redacted.jsonl'), lines ? `${lines}\n` : '');
    const totalHits = Object.values(hits).reduce((a, b) => a + b, 0);
    manifest.redaction = { applied: true, rulesVersion, hits: totalHits };
    writeFileSync(manifestPath, `${JSON.stringify(manifest, null, 2)}\n`);
    for (const [type, n] of Object.entries(hits)) {
      stats.hits[type] = (stats.hits[type] ?? 0) + n;
    }
    stats.sessions += 1;
    log(`redacted ${id} (${totalHits} hits)`);
  }
  return stats;
}

export function auditSessions({ archiveRoot = DEFAULT_ARCHIVE_ROOT } = {}) {
  const report = { sessions: 0, unredacted: [], staleRules: [], residualBySession: {} };
  for (const { id, dir } of sessionDirs(archiveRoot)) {
    const manifestPath = join(dir, 'manifest.json');
    const redactedPath = join(dir, 'redacted.jsonl');
    if (!existsSync(manifestPath)) continue;
    const manifest = JSON.parse(readFileSync(manifestPath, 'utf8'));
    if (!existsSync(redactedPath) || manifest.redaction?.applied !== true) {
      report.unredacted.push(id);
      continue;
    }
    if (manifest.redaction.rulesVersion !== RULES_VERSION) report.staleRules.push(id);
    const lines = readFileSync(redactedPath, 'utf8').split('\n').filter(Boolean);
    const events = lines.map((line) => {
      try {
        return JSON.parse(line);
      } catch {
        return line; // unparseable line audits as one raw string, conservatively
      }
    });
    const residual = auditEvents(events);
    if (Object.keys(residual).length > 0) report.residualBySession[id] = residual;
    report.sessions += 1;
  }
  return report;
}
