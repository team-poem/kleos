import test from 'node:test';
import assert from 'node:assert/strict';
import { redactString, redactEvents, auditText, RULES_VERSION } from '../src/redact.js';

// Synthetic secrets only — shapes match real formats, values are fake.

test('redactString masks known secret patterns and counts hits', () => {
  const hits = {};
  const out = redactString(
    'key sk-abcdefghijklmnop1234 gh ghp_ABCDEFGHIJKLMNOPQRST12 aws AKIAABCDEFGHIJKLMNOP '
    + 'jwt eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.abcdef123',
    [], hits,
  );
  assert.ok(out.includes('[REDACTED:api-key]'));
  assert.ok(out.includes('[REDACTED:github-token]'));
  assert.ok(out.includes('[REDACTED:aws-key]'));
  assert.ok(out.includes('[REDACTED:jwt]'));
  assert.equal(Object.values(hits).reduce((a, b) => a + b, 0), 4);
});

test('assignment rule keeps the key name and masks the value', () => {
  const hits = {};
  const out = redactString('DB_PASSWORD=hunter2secret and token: "abc123def"', [], hits);
  assert.ok(out.includes('PASSWORD=[REDACTED:credential]'));
  assert.ok(out.includes('token: [REDACTED:credential]'));
});

test('home path prefix becomes ~', () => {
  const hits = {};
  const out = redactString('read /Users/kang/lunch/a.txt', ['/Users/kang'], hits);
  assert.equal(out, 'read ~/lunch/a.txt');
  assert.equal(hits['home-path'], 1);
});

test('sensitive-file tool results are fully masked', () => {
  const events = [
    {
      type: 'assistant',
      message: { content: [{ type: 'tool_use', id: 'r1', name: 'Read', input: { file_path: '/app/.env.production' } }] },
    },
    {
      type: 'user',
      message: { content: [{ type: 'tool_result', tool_use_id: 'r1', content: 'SECRET_UNKNOWN_FORMAT abcxyz' }] },
    },
  ];
  const { events: red, hits } = redactEvents(events);
  assert.equal(red[1].message.content[0].content, '[REDACTED:sensitive-file]');
  assert.equal(hits['sensitive-file'], 1);
});

test('auditText finds nothing after redaction, something before', () => {
  const dirty = 'sk-abcdefghijklmnop1234 PASSWORD=hunter2secret';
  assert.ok(Object.keys(auditText(dirty)).length > 0);
  const hits = {};
  const clean = redactString(dirty, [], hits);
  assert.deepEqual(auditText(clean), {});
  assert.equal(typeof RULES_VERSION, 'number');
});

test('credential-named JSON keys are masked even without pattern match', () => {
  const events = [{ type: 'x', config: { apiKey: 'plainvalue123', note: 'safe' } }];
  const { events: red, hits } = redactEvents(events);
  assert.equal(red[0].config.apiKey, '[REDACTED:credential]');
  assert.equal(red[0].config.note, 'safe');
  assert.ok(hits.credential >= 1);
});

test('auditEvents ignores JSON escape artifacts but catches real residue', async () => {
  const { auditEvents } = await import('../src/redact.js');
  // "PASSWORD=" followed by a newline is not a secret value
  assert.deepEqual(auditEvents([{ text: 'GMAIL_APP_PASSWORD=\n28 more text' }]), {});
  const residual = auditEvents([{ text: 'leaked sk-abcdefghijklmnop1234' }]);
  assert.ok(residual['api-key'] >= 1);
});
