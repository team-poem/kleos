import test from 'node:test';
import assert from 'node:assert/strict';
import { mkdtempSync, mkdirSync, writeFileSync, existsSync, readdirSync } from 'node:fs';
import { join } from 'node:path';
import { tmpdir } from 'node:os';
import { syncEligibility, syncSessions } from '../src/sync.js';
import { createStore } from '../src/store.js';
import { RULES_VERSION } from '../src/redact.js';

const okManifest = { redaction: { applied: true, rulesVersion: RULES_VERSION, hits: 1 } };

test('syncEligibility is fail-closed', () => {
  assert.equal(syncEligibility(okManifest, { redactedExists: false }).ok, false);
  assert.equal(syncEligibility({ redaction: { applied: false } }, { redactedExists: true }).ok, false);
  assert.equal(
    syncEligibility({ redaction: { applied: true, rulesVersion: RULES_VERSION - 1 } }, { redactedExists: true }).ok,
    false,
  );
  assert.equal(
    syncEligibility(okManifest, { redactedExists: true, redactedMtimeMs: 100, sourceMtimeMs: 200 }).ok,
    false, // redacted copy predates the source — stale
  );
  assert.equal(
    syncEligibility(okManifest, { redactedExists: true, redactedMtimeMs: 300, sourceMtimeMs: 200 }).ok,
    true,
  );
});

test('syncSessions uploads only redacted+manifest, never the transcript', () => {
  const tmp = mkdtempSync(join(tmpdir(), 'kleos-sync-'));
  const archiveRoot = join(tmp, 'archive');
  const storeRoot = join(tmp, 'store');

  const eligible = join(archiveRoot, 'sessions', 's-ok');
  mkdirSync(eligible, { recursive: true });
  writeFileSync(join(eligible, 'manifest.json'), JSON.stringify(okManifest));
  writeFileSync(join(eligible, 'redacted.jsonl'), '{"type":"user"}\n');
  writeFileSync(join(eligible, 'transcript.jsonl'), 'ORIGINAL - MUST NOT LEAVE\n');

  const unredacted = join(archiveRoot, 'sessions', 's-raw');
  mkdirSync(unredacted, { recursive: true });
  writeFileSync(join(unredacted, 'manifest.json'), JSON.stringify({ redaction: { applied: false } }));

  const store = createStore(`file://${storeRoot}`);
  const stats = syncSessions(store, { archiveRoot });

  assert.equal(stats.uploaded, 1);
  assert.deepEqual(stats.skipped, [{ id: 's-raw', reason: 'no redacted copy' }]);
  assert.deepEqual(readdirSync(join(storeRoot, 'sessions', 's-ok')).sort(), ['manifest.json', 'redacted.jsonl']);
  assert.equal(existsSync(join(storeRoot, 'sessions', 's-ok', 'transcript.jsonl')), false);
  assert.equal(existsSync(join(storeRoot, 'sessions', 's-raw')), false);
});

test('dry-run uploads nothing', () => {
  const tmp = mkdtempSync(join(tmpdir(), 'kleos-dry-'));
  const archiveRoot = join(tmp, 'archive');
  const storeRoot = join(tmp, 'store');
  const dir = join(archiveRoot, 'sessions', 's1');
  mkdirSync(dir, { recursive: true });
  writeFileSync(join(dir, 'manifest.json'), JSON.stringify(okManifest));
  writeFileSync(join(dir, 'redacted.jsonl'), '{}\n');
  const stats = syncSessions(createStore(`file://${storeRoot}`), { archiveRoot, dryRun: true });
  assert.equal(stats.uploaded, 1);
  assert.equal(existsSync(join(storeRoot, 'sessions')), false);
});

test('createStore rejects unknown schemes', () => {
  assert.throws(() => createStore('s3://bucket/prefix'), /only file:\/\//);
});

test('sharedManifest masks home paths in values and keys', async () => {
  const { sharedManifest } = await import('../src/sync.js');
  const shared = sharedManifest(
    { cwd: '/home/u/repo', source: { path: '/home/u/.claude/x.jsonl' }, map: { '/home/u/a': 1 } },
    '/home/u',
  );
  assert.equal(shared.cwd, '~/repo');
  assert.equal(shared.source.path, '~/.claude/x.jsonl');
  assert.deepEqual(shared.map, { '~/a': 1 });
});

test('redaction masks home paths appearing as object keys', async () => {
  const { redactEvents } = await import('../src/redact.js');
  const { events } = redactEvents(
    [{ type: 'x', trackedFileBackups: { '/home/u/f.txt': 'id1' } }],
    { home: '/home/u' },
  );
  assert.deepEqual(events[0].trackedFileBackups, { '~/f.txt': 'id1' });
});
