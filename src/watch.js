import { watch } from 'node:fs';
import { indexTranscripts, DEFAULT_ARCHIVE_ROOT, DEFAULT_TRANSCRIPTS_ROOT } from './indexer.js';
import { redactSessions } from './redactor.js';
import { syncSessions } from './sync.js';
import { createStore, loadConfig } from './store.js';

// One pipeline cycle (spec 6-1 watch): incremental index -> redact only what
// changed -> fail-closed sync when a store is configured.
export async function runCycle({ archiveRoot, transcriptsRoot, storeUrl = loadConfig().store, log = () => {} } = {}) {
  const { stats } = await indexTranscripts({ archiveRoot, transcriptsRoot });
  let redacted = 0;
  let uploaded = 0;
  if (stats.indexedIds.length > 0) {
    const r = await redactSessions({ archiveRoot, only: new Set(stats.indexedIds) });
    redacted = r.sessions;
    if (storeUrl) {
      const s = syncSessions(createStore(storeUrl), { archiveRoot });
      uploaded = s.uploaded;
    }
  }
  log(`cycle: indexed ${stats.indexed}, redacted ${redacted}, uploaded ${uploaded}`);
  return { stats, redacted, uploaded };
}

// Resident watcher. Cycles are debounced and serialized; a failing cycle logs
// and keeps the daemon alive (unexpected errors still surface in the log).
export function startWatcher({
  archiveRoot = DEFAULT_ARCHIVE_ROOT,
  transcriptsRoot = DEFAULT_TRANSCRIPTS_ROOT,
  debounceMs = 1500,
  storeUrl = loadConfig().store,
  log = () => {},
} = {}) {
  let timer = null;
  let running = false;
  let pendingWhileRunning = false;

  const cycle = async () => {
    if (running) {
      pendingWhileRunning = true;
      return;
    }
    running = true;
    try {
      await runCycle({ archiveRoot, transcriptsRoot, storeUrl, log });
    } catch (err) {
      log(`cycle failed: ${err.message}`);
    } finally {
      running = false;
      if (pendingWhileRunning) {
        pendingWhileRunning = false;
        schedule();
      }
    }
  };

  const schedule = () => {
    clearTimeout(timer);
    timer = setTimeout(cycle, debounceMs);
  };

  const watcher = watch(transcriptsRoot, { recursive: true }, (_event, filename) => {
    if (filename && filename.endsWith('.jsonl')) schedule();
  });

  return {
    close() {
      clearTimeout(timer);
      watcher.close();
    },
    // exposed for tests and the initial cycle at startup
    runCycle: cycle,
  };
}
