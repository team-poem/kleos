import test from 'node:test';
import assert from 'node:assert/strict';
import { mkdtempSync, mkdirSync, writeFileSync, existsSync } from 'node:fs';
import { join } from 'node:path';
import { tmpdir } from 'node:os';
import { runCycle, startWatcher } from '../src/watch.js';

function makeRoots() {
  const tmp = mkdtempSync(join(tmpdir(), 'kleos-watch-'));
  const transcriptsRoot = join(tmp, 'projects');
  const archiveRoot = join(tmp, 'archive');
  mkdirSync(join(transcriptsRoot, 'proj-a'), { recursive: true });
  return { transcriptsRoot, archiveRoot };
}

const sessionLine = JSON.stringify({
  type: 'user', timestamp: '2026-08-04T01:00:00Z', message: { content: 'hello' },
});

test('runCycle indexes and redacts new sessions, sync off without store', async () => {
  const { transcriptsRoot, archiveRoot } = makeRoots();
  writeFileSync(join(transcriptsRoot, 'proj-a', 'w1.jsonl'), `${sessionLine}\n`);
  const result = await runCycle({ archiveRoot, transcriptsRoot, storeUrl: null });
  assert.equal(result.stats.indexed, 1);
  assert.equal(result.redacted, 1);
  assert.equal(result.uploaded, 0);
  assert.ok(existsSync(join(archiveRoot, 'sessions', 'w1', 'manifest.json')));
  assert.ok(existsSync(join(archiveRoot, 'sessions', 'w1', 'redacted.jsonl')));

  // second cycle: nothing changed, nothing re-indexed
  const again = await runCycle({ archiveRoot, transcriptsRoot, storeUrl: null });
  assert.equal(again.stats.indexed, 0);
  assert.equal(again.stats.skipped, 1);
});

test('watcher reacts to a new transcript file', async () => {
  const { transcriptsRoot, archiveRoot } = makeRoots();
  const cycles = [];
  const watcher = startWatcher({
    archiveRoot,
    transcriptsRoot,
    storeUrl: null,
    debounceMs: 150,
    log: (line) => cycles.push(line),
  });
  try {
    // FSEvents (macOS) drops events fired before the watcher is fully armed.
    await new Promise((r) => setTimeout(r, 600));
    writeFileSync(join(transcriptsRoot, 'proj-a', 'w2.jsonl'), `${sessionLine}\n`);
    const deadline = Date.now() + 4000;
    while (!existsSync(join(archiveRoot, 'sessions', 'w2', 'manifest.json'))) {
      if (Date.now() > deadline) throw new Error(`watcher never indexed; log: ${cycles.join(' | ')}`);
      await new Promise((r) => setTimeout(r, 100));
    }
    assert.ok(cycles.some((line) => line.includes('indexed 1')));
  } finally {
    watcher.close();
  }
});
