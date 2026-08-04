import { readdirSync, readFileSync, statSync, existsSync } from 'node:fs';
import { join } from 'node:path';
import { homedir } from 'node:os';
import { RULES_VERSION, redactString } from './redact.js';
import { DEFAULT_ARCHIVE_ROOT } from './indexer.js';

// The shared manifest variant masks machine-local paths (spec 4-4: cwd is
// masked in shared copies). The local manifest keeps them for local viewing.
export function sharedManifest(manifest, home = homedir()) {
  const hits = {};
  const mask = (value) => {
    if (typeof value === 'string') return redactString(value, home ? [home] : [], hits);
    if (Array.isArray(value)) return value.map(mask);
    if (value && typeof value === 'object') {
      return Object.fromEntries(Object.entries(value).map(([k, v]) => [mask(k), mask(v)]));
    }
    return value;
  };
  return mask(manifest);
}

// Fail-closed eligibility (spec §1 decision 5): absence of proof means no
// upload. Pure — file facts come in as arguments.
export function syncEligibility(manifest, { redactedExists, redactedMtimeMs, sourceMtimeMs }) {
  if (!redactedExists) return { ok: false, reason: 'no redacted copy' };
  if (manifest?.redaction?.applied !== true) return { ok: false, reason: 'redaction not applied' };
  if (manifest.redaction.rulesVersion !== RULES_VERSION) {
    return { ok: false, reason: `stale rules v${manifest.redaction.rulesVersion} (current v${RULES_VERSION})` };
  }
  if (sourceMtimeMs != null && redactedMtimeMs != null && redactedMtimeMs < sourceMtimeMs) {
    return { ok: false, reason: 'redacted copy is older than the source transcript' };
  }
  return { ok: true, reason: 'ok' };
}

// Uploads redacted.jsonl + manifest.json per eligible session. The original
// transcript is never a candidate — it does not appear anywhere in this file
// on purpose.
export function syncSessions(store, { archiveRoot = DEFAULT_ARCHIVE_ROOT, dryRun = false, log = () => {} } = {}) {
  const stats = { uploaded: 0, skipped: [], dryRun };
  const sessionsRoot = join(archiveRoot, 'sessions');
  if (!existsSync(sessionsRoot)) return stats;
  for (const id of readdirSync(sessionsRoot)) {
    const dir = join(sessionsRoot, id);
    const manifestPath = join(dir, 'manifest.json');
    const redactedPath = join(dir, 'redacted.jsonl');
    if (!existsSync(manifestPath)) continue;
    const manifest = JSON.parse(readFileSync(manifestPath, 'utf8'));
    const redactedExists = existsSync(redactedPath);
    const sourcePath = manifest.source?.path;
    const eligibility = syncEligibility(manifest, {
      redactedExists,
      redactedMtimeMs: redactedExists ? statSync(redactedPath).mtimeMs : null,
      sourceMtimeMs: sourcePath && existsSync(sourcePath) ? statSync(sourcePath).mtimeMs : null,
    });
    if (!eligibility.ok) {
      stats.skipped.push({ id, reason: eligibility.reason });
      continue;
    }
    if (!dryRun) {
      store.upload(`sessions/${id}/redacted.jsonl`, redactedPath);
      store.uploadData(`sessions/${id}/manifest.json`, `${JSON.stringify(sharedManifest(manifest), null, 2)}\n`);
    }
    stats.uploaded += 1;
    log(`${dryRun ? 'would upload' : 'uploaded'} ${id}`);
  }
  return stats;
}
