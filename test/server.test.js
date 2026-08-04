import test from 'node:test';
import assert from 'node:assert/strict';
import { mkdtempSync, mkdirSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { tmpdir } from 'node:os';
import { escapeHtml, renderSessionList, createViewer } from '../src/server.js';

test('escapeHtml neutralizes markup', () => {
  assert.equal(escapeHtml('<script>x&"y"</script>'), '&lt;script&gt;x&amp;&quot;y&quot;&lt;/script&gt;');
});

test('renderSessionList escapes user-controlled titles', () => {
  const html = renderSessionList({
    sessions: { s1: { title: '<img onerror=1>', repo: 'g/t/r', branches: ['main'], timeRange: ['a', 'b'] } },
    commits: {},
  });
  assert.ok(!html.includes('<img onerror'));
  assert.ok(html.includes('&lt;img onerror=1&gt;'));
});

test('viewer serves list, timeline, and commit reverse lookup', async () => {
  const tmp = mkdtempSync(join(tmpdir(), 'kleos-viewer-'));
  const sessionDir = join(tmp, 'sessions', 's1');
  mkdirSync(sessionDir, { recursive: true });
  const transcriptPath = join(tmp, 'source.jsonl');
  writeFileSync(transcriptPath, `${JSON.stringify({
    type: 'user', timestamp: '2026-08-04T01:00:00Z', message: { content: 'find the bug' },
  })}\n`);
  writeFileSync(join(sessionDir, 'manifest.json'), JSON.stringify({
    title: 'fixture session',
    repo: { canonicalId: 'g/t/r' },
    branches: ['main'],
    usage: { inputTokens: 1000, outputTokens: 100 },
    commits: [{ sha: 'abc1234', evidence: ['bash-output'] }],
    source: { path: transcriptPath },
  }));
  writeFileSync(join(tmp, 'index.json'), JSON.stringify({
    sessions: { s1: { title: 'fixture session', repo: 'g/t/r', commits: 1, humanPrompts: 1, timeRange: ['a', 'b'] } },
    commits: { abc1234: { sessions: ['s1'], repo: 'g/t/r', confirmed: true } },
  }));

  const server = createViewer({ archiveRoot: tmp });
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  const base = `http://127.0.0.1:${server.address().port}`;

  const list = await (await fetch(`${base}/`)).text();
  assert.ok(list.includes('fixture session'));

  const timeline = await (await fetch(`${base}/s/s1`)).text();
  assert.ok(timeline.includes('find the bug'));
  assert.ok(timeline.includes('confirmed') || timeline.includes('commits'));

  const commit = await (await fetch(`${base}/c/abc12`)).text();
  assert.ok(commit.includes('fixture session'));
  assert.ok(commit.includes('confirmed'));

  const missing = await fetch(`${base}/c/ffffff`);
  assert.equal(missing.status, 404);

  server.close();
});
