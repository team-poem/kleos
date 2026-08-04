import test from 'node:test';
import assert from 'node:assert/strict';
import { buildTimeline } from '../src/timeline.js';

const events = [
  { type: 'user', timestamp: '2026-08-04T01:00:00Z', message: { content: 'fix the bug' } },
  {
    type: 'assistant',
    timestamp: '2026-08-04T01:01:00Z',
    message: {
      model: 'claude-fable-5',
      content: [
        { type: 'text', text: 'Found it.' },
        { type: 'tool_use', id: 't1', name: 'Bash', input: { command: 'git commit -am fix' } },
      ],
    },
  },
  {
    type: 'user',
    timestamp: '2026-08-04T01:02:00Z',
    message: { content: [{ type: 'tool_result', tool_use_id: 't1', content: '[main abc1234] fix' }] },
  },
  { type: 'user', isSidechain: true, timestamp: '2026-08-04T01:03:00Z', message: { content: 'subagent noise' } },
];

test('buildTimeline: human + assistant + commit, tools excluded by default', () => {
  const t = buildTimeline(events);
  assert.deepEqual(t.map((e) => e.kind), ['human', 'assistant', 'commit']);
  assert.equal(t[2].text, 'abc1234');
  assert.equal(t[2].time, '2026-08-04T01:02:00Z');
});

test('buildTimeline: --tools includes tool calls in timestamp order', () => {
  const t = buildTimeline(events, { includeTools: true });
  assert.deepEqual(t.map((e) => e.kind), ['human', 'assistant', 'tool', 'commit']);
  assert.equal(t[2].label, 'Bash');
  assert.equal(t[2].text, 'git commit -am fix');
});
