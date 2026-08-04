#!/usr/bin/env node
import { readFileSync, mkdirSync, existsSync } from 'node:fs';
import { join } from 'node:path';
import {
  DEFAULT_ARCHIVE_ROOT,
  indexTranscripts,
  findInIndex,
} from './src/indexer.js';

const HELP = `kleos — agent session provenance. Deeds vanish; the record endures.

Usage:
  kleos init [--store <url>]  create the local archive; set team store; install git hook
  kleos index [--all]         index Claude Code transcripts (--all: full rescan)
  kleos show <session|sha> [--timeline] [--tools]
                              show sessions; --timeline renders the conversation
  kleos watch                 resident mode: auto index+redact+sync on changes
  kleos serve [--port]        local web viewer (list, timeline, /c/<sha> links)
  kleos redact [--audit]      create shareable redacted copies; --audit checks residue
  kleos sync [--dry-run]      upload redacted+manifest to the team store (fail-closed)
  kleos help                  show this help
`;

function loadIndexOrExit() {
  const indexPath = join(DEFAULT_ARCHIVE_ROOT, 'index.json');
  if (!existsSync(indexPath)) {
    console.error('no index yet — run `kleos index` first');
    process.exit(1);
  }
  return JSON.parse(readFileSync(indexPath, 'utf8'));
}

const MARKS = { human: '●', assistant: '○', tool: '·', commit: '✓' };

function oneLine(text, max = 110) {
  const flat = text.replace(/\s*\n\s*/g, ' ⏎ ').trim();
  return flat.length > max ? `${flat.slice(0, max)}…` : flat;
}

async function printTimeline(sessionId, { includeTools }) {
  const manifestPath = join(DEFAULT_ARCHIVE_ROOT, 'sessions', sessionId, 'manifest.json');
  if (!existsSync(manifestPath)) {
    console.error(`no manifest for ${sessionId} — run \`kleos index\` first`);
    process.exit(1);
  }
  const manifest = JSON.parse(readFileSync(manifestPath, 'utf8'));
  if (!manifest.source?.path || !existsSync(manifest.source.path)) {
    console.error('original transcript is not available on this machine');
    process.exit(1);
  }
  const { readTranscript } = await import('./src/transcript.js');
  const { buildTimeline } = await import('./src/timeline.js');
  const { events } = await readTranscript(manifest.source.path);
  const dim = process.stdout.isTTY ? (s) => `\x1b[2m${s}\x1b[0m` : (s) => s;
  console.log('');
  for (const entry of buildTimeline(events, { includeTools })) {
    const hhmm = entry.time ? entry.time.slice(11, 16) : '--:--';
    const line = `  ${MARKS[entry.kind]} [${hhmm}] ${entry.label}: ${oneLine(entry.text)}`;
    console.log(entry.kind === 'tool' ? dim(line) : line);
  }
}

function printSession(id, row) {
  const range = row.timeRange?.map((t) => t ?? '?').join(' → ');
  console.log(`  ${id}`);
  console.log(`    title:    ${row.title ?? '(untitled)'}`);
  console.log(`    repo:     ${row.repo ?? '(unknown)'}  branches: ${row.branches?.join(', ') || '-'}`);
  console.log(`    commits:  ${row.commits} confirmed + ${row.inferredCommits ?? 0} inferred  prs: ${row.prs}  prompts: ${row.humanPrompts}`);
  console.log(`    time:     ${range}`);
}

const [, , command, ...args] = process.argv;

switch (command) {
  case 'init': {
    mkdirSync(join(DEFAULT_ARCHIVE_ROOT, 'sessions'), { recursive: true });
    console.log(`archive ready at ${DEFAULT_ARCHIVE_ROOT}`);
    const storeArg = args.indexOf('--store');
    if (storeArg !== -1 && args[storeArg + 1]) {
      const { loadConfig, saveConfig, createStore } = await import('./src/store.js');
      createStore(args[storeArg + 1]); // validates the url
      saveConfig({ ...loadConfig(), store: args[storeArg + 1] });
      console.log(`team store set: ${args[storeArg + 1]}`);
    }
    const { installHook } = await import('./src/hook.js');
    const result = installHook(process.cwd());
    if (result === 'installed') {
      console.log('git hook installed: prepare-commit-msg (Agent-Session trailer)');
    } else if (result === 'foreign') {
      console.log('skipped git hook: a prepare-commit-msg hook from another tool exists');
    }
    break;
  }
  case 'index': {
    const all = args.includes('--all');
    const t0 = Date.now();
    const { stats } = await indexTranscripts({ all });
    const secs = ((Date.now() - t0) / 1000).toFixed(1);
    console.log(
      `scanned ${stats.scanned} transcripts in ${secs}s — `
      + `indexed ${stats.indexed}, skipped ${stats.skipped}, `
      + `commits ${stats.commits} confirmed + ${stats.inferred} inferred, `
      + `bad lines ${stats.badLines}, errors ${stats.errors}`,
    );
    console.log(`archive: ${DEFAULT_ARCHIVE_ROOT}`);
    break;
  }
  case 'show': {
    const query = args.find((a) => !a.startsWith('--'));
    if (!query) {
      console.error('usage: kleos show <session-id|commit-sha> [--timeline] [--tools]');
      process.exit(1);
    }
    const index = loadIndexOrExit();
    const found = findInIndex(index, query);
    if (found.kind === 'none') {
      console.error(`nothing matches "${query}"`);
      process.exit(1);
    }
    if (found.kind === 'commit') {
      const labels = found.shas.map((sha, i) => {
        const repo = found.repos[i] ? ` (${found.repos[i]})` : '';
        const grade = found.confirmed[i] ? 'confirmed' : 'inferred';
        return `${sha.slice(0, 12)}${repo} [${grade}]`;
      });
      console.log(`commit ${labels.join(', ')} was produced by:`);
    }
    for (const id of found.sessionIds) printSession(id, index.sessions[id]);
    if (args.includes('--timeline')) {
      if (found.sessionIds.length !== 1) {
        console.error('--timeline needs exactly one matching session');
        process.exit(1);
      }
      await printTimeline(found.sessionIds[0], { includeTools: args.includes('--tools') });
    }
    break;
  }
  case 'watch': {
    const { startWatcher } = await import('./src/watch.js');
    const log = (line) => console.log(`[${new Date().toISOString().slice(11, 19)}] ${line}`);
    const watcher = startWatcher({ log });
    console.log('kleos watch — indexing new sessions as they change (ctrl-c to stop)');
    await watcher.runCycle();
    break;
  }
  case 'serve': {
    const { createViewer } = await import('./src/server.js');
    const portArg = args.indexOf('--port');
    const port = portArg !== -1 ? Number(args[portArg + 1]) : 4747;
    const server = createViewer({ archiveRoot: DEFAULT_ARCHIVE_ROOT });
    server.listen(port, '127.0.0.1', () => {
      console.log(`kleos viewer at http://127.0.0.1:${port}`);
      console.log('deep links: /s/<session>  /c/<commit-sha>');
    });
    break;
  }
  case 'sync': {
    const { loadConfig, createStore } = await import('./src/store.js');
    const { syncSessions } = await import('./src/sync.js');
    const config = loadConfig();
    if (!config.store) {
      console.error('no team store configured — run `kleos init --store file:///path/to/store`');
      process.exit(1);
    }
    const store = createStore(config.store);
    const stats = syncSessions(store, { dryRun: args.includes('--dry-run') });
    const verb = stats.dryRun ? 'would upload' : 'uploaded';
    console.log(`${verb} ${stats.uploaded} sessions to ${config.store}`);
    if (stats.skipped.length > 0) {
      const byReason = {};
      for (const s of stats.skipped) byReason[s.reason] = (byReason[s.reason] ?? 0) + 1;
      for (const [reason, n] of Object.entries(byReason)) {
        console.log(`skipped ${n}: ${reason}`);
      }
    }
    break;
  }
  case 'redact': {
    const { redactSessions, auditSessions } = await import('./src/redactor.js');
    if (args.includes('--audit')) {
      const report = auditSessions();
      console.log(`audited ${report.sessions} redacted sessions`);
      if (report.unredacted.length > 0) {
        console.log(`unredacted sessions: ${report.unredacted.length} (run \`kleos redact\`)`);
      }
      if (report.staleRules.length > 0) {
        console.log(`stale rules: ${report.staleRules.length} sessions redacted by an older rules version`);
      }
      const leaky = Object.entries(report.residualBySession);
      if (leaky.length > 0) {
        console.error(`RESIDUAL SECRETS in ${leaky.length} session(s):`);
        for (const [id, residual] of leaky) console.error(`  ${id}: ${JSON.stringify(residual)}`);
        process.exit(1);
      }
      console.log('residual secrets: 0 (known patterns)');
      break;
    }
    const stats = await redactSessions();
    const hitSummary = Object.entries(stats.hits).map(([t, n]) => `${t}:${n}`).join(' ') || 'none';
    console.log(`redacted ${stats.sessions} sessions (skipped ${stats.skippedNoSource} without source)`);
    console.log(`hits — ${hitSummary}`);
    break;
  }
  case 'help':
  case '--help':
  case undefined: {
    console.log(HELP);
    break;
  }
  case '--version': {
    const pkg = JSON.parse(readFileSync(new URL('./package.json', import.meta.url), 'utf8'));
    console.log(pkg.version);
    break;
  }
  default: {
    console.error(`unknown command "${command}" — try \`kleos help\``);
    process.exit(1);
  }
}
