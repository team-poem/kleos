import test from 'node:test';
import assert from 'node:assert/strict';
import { mergeCommits, isConfirmed } from '../src/join.js';

test('mergeCommits adds evidence to prefix-matching commits and upgrades sha', () => {
  const confirmed = [{ sha: 'abc1234', evidence: ['bash-output'], repo: 'g/t/r' }];
  const full = 'abc1234000000000000000000000000000000000';
  const merged = mergeCommits(confirmed, [{ sha: full, repo: 'g/t/r' }]);
  assert.equal(merged.length, 1);
  assert.deepEqual(merged[0].evidence, ['bash-output', 'time-window']);
  assert.equal(merged[0].sha, full);
  assert.equal(isConfirmed(merged[0]), true);
});

test('mergeCommits joins unmatched candidates as inferred links', () => {
  const merged = mergeCommits(
    [{ sha: 'abc1234', evidence: ['bash-output'], repo: 'g/t/r' }],
    [{ sha: 'ffff111', repo: 'g/t/r' }],
  );
  assert.equal(merged.length, 2);
  assert.deepEqual(merged[1], { sha: 'ffff111', repo: 'g/t/r', evidence: ['time-window'] });
  assert.equal(isConfirmed(merged[1]), false);
});
