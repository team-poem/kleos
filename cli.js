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
  kleos init                  create the local archive directory
  kleos index [--all]         index Claude Code transcripts (--all: full rescan)
  kleos show <session|sha>    show sessions by session-id or commit-sha prefix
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
    if (!args[0]) {
      console.error('usage: kleos show <session-id|commit-sha>');
      process.exit(1);
    }
    const index = loadIndexOrExit();
    const found = findInIndex(index, args[0]);
    if (found.kind === 'none') {
      console.error(`nothing matches "${args[0]}"`);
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
