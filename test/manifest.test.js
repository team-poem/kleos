import test from 'node:test';
import assert from 'node:assert/strict';
import { writeFileSync, mkdtempSync } from 'node:fs';
import { join } from 'node:path';
import { tmpdir } from 'node:os';
import { readTranscript } from '../src/transcript.js';
import { normalizeRemote } from '../src/git.js';
import { buildManifest, extractCommits, effectiveCommandCwd, isHumanPrompt } from '../src/manifest.js';

// Synthetic fixtures only — never real transcript lines (see testing.md).

const bashCommit = (id, command) => ({
  type: 'assistant',
  timestamp: '2026-08-04T05:00:00Z',
  gitBranch: 'main',
  message: {
    model: 'claude-fable-5',
    usage: { input_tokens: 100, output_tokens: 20 },
    content: [{ type: 'tool_use', id, name: 'Bash', input: { command } }],
  },
});

const toolResult = (id, text) => ({
  type: 'user',
  message: { content: [{ type: 'tool_result', tool_use_id: id, content: [{ type: 'text', text }] }] },
});

test('extractCommits pairs git commit tool_use with result sha', () => {
  const events = [
    bashCommit('t1', 'git commit -m "feat: x"'),
    toolResult('t1', '[main 4db5188] feat: x\n 3 files changed'),
    bashCommit('t2', 'git status'), // not a commit — must be ignored
    toolResult('t2', '[main deadbee] should not appear'),
  ];
  // t2 is git status; regex on command must not treat it as commit
  const commits = extractCommits(events);
  assert.deepEqual(commits, [{ sha: '4db5188', evidence: ['bash-output'], cwd: null, timestamp: null }]);
});

test('effectiveCommandCwd honors a cd prefix in the command', () => {
  assert.equal(effectiveCommandCwd('git commit -m x', '/home/a'), '/home/a');
  assert.equal(effectiveCommandCwd('cd /other/repo && git commit -m x', '/home/a'), '/other/repo');
  assert.equal(effectiveCommandCwd('cd sub && git commit', '/home/a'), '/home/a/sub');
  assert.equal(effectiveCommandCwd('cd "/with space/r" && git commit', '/home/a'), '/with space/r');
});

test('commits are attributed to the repo of their effective cwd', () => {
  const events = [
    { type: 'user', cwd: '/home/main-repo', message: { content: 'go' } },
    {
      type: 'assistant',
      cwd: '/home/main-repo',
      message: {
        content: [{
          type: 'tool_use', id: 'c1', name: 'Bash',
          input: { command: 'cd /home/other-repo && git commit -am x' },
        }],
      },
    },
    toolResult('c1', '[main abc1234] x'),
  ];
  const repoByCwd = { '/home/main-repo': 'github.com/t/main', '/home/other-repo': 'github.com/t/other' };
  const m = buildManifest(events, { sessionId: 's', resolveRepo: (cwd) => repoByCwd[cwd] ?? null });
  assert.equal(m.repo.canonicalId, 'github.com/t/main');
  assert.equal(m.commits[0].repo, 'github.com/t/other');
});

test('human prompt detection excludes tool results, sidechains, meta', () => {
  assert.equal(isHumanPrompt({ type: 'user', message: { content: 'hello' } }), true);
  assert.equal(isHumanPrompt({ type: 'user', message: { content: [{ type: 'tool_result' }] } }), false);
  assert.equal(isHumanPrompt({ type: 'user', isSidechain: true, message: { content: 'x' } }), false);
  assert.equal(isHumanPrompt({ type: 'user', isMeta: true, message: { content: 'x' } }), false);
});

test('buildManifest aggregates fields and tolerates unknown events', () => {
  const events = [
    { type: 'ai-title', aiTitle: 'fix the loop' },
    { type: 'mystery-event', foo: 1 }, // unknown type — passthrough, no throw
    { type: 'user', timestamp: '2026-08-04T04:00:00Z', cwd: '/tmp/repo', message: { content: 'do it' } },
    bashCommit('t1', 'git commit -am wip'),
    toolResult('t1', '[feat/x abc1234] wip'),
    {
      type: 'assistant',
      timestamp: '2026-08-04T06:00:00Z',
      cwd: '/tmp/repo',
      message: {
        model: 'claude-fable-5',
        content: [{ type: 'tool_use', id: 't9', name: 'Edit', input: { file_path: '/tmp/repo/src/a.js' } }],
      },
    },
  ];
  const m = buildManifest(events, { sessionId: 's1', resolveRepo: () => 'github.com/team-poem/kleos' });
  assert.equal(m.title, 'fix the loop');
  assert.equal(m.repo.canonicalId, 'github.com/team-poem/kleos');
  assert.deepEqual(m.commits, [{ sha: 'abc1234', evidence: ['bash-output'], timestamp: null, repo: 'github.com/team-poem/kleos' }]);
  assert.deepEqual(m.filesTouched, ['src/a.js']); // relativized against cwd
  assert.equal(m.counts.humanPrompts, 1);
  assert.equal(m.counts.toolCalls, 2);
  assert.equal(m.timeRange[0], '2026-08-04T04:00:00Z');
  assert.equal(m.timeRange[1], '2026-08-04T06:00:00Z');
});

test('normalizeRemote handles ssh and https forms', () => {
  assert.equal(normalizeRemote('git@github.com:team-poem/kleos.git'), 'github.com/team-poem/kleos');
  assert.equal(normalizeRemote('https://github.com/team-poem/kleos.git'), 'github.com/team-poem/kleos');
  assert.equal(normalizeRemote('https://user@gitlab.com/a/b/'), 'gitlab.com/a/b');
  assert.equal(normalizeRemote('not a url'), null);
});

test('readTranscript survives garbage lines', async () => {
  const dir = mkdtempSync(join(tmpdir(), 'kleos-test-'));
  const file = join(dir, 's.jsonl');
  writeFileSync(file, '{"type":"user"}\nnot json at all\n\n{"type":"assistant"}\n');
  const { events, badLines } = await readTranscript(file);
  assert.equal(events.length, 2);
  assert.equal(badLines, 1);
});
