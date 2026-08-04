// Evidence merge rules (spec §5): E1/E3 make a confirmed link, E2 alone makes
// an inferred link. Pure function — git access happens in the caller.

const CONFIRMED_EVIDENCE = new Set(['bash-output', 'trailer']);

export function isConfirmed(commit) {
  return commit.evidence.some((e) => CONFIRMED_EVIDENCE.has(e));
}

// Merges E2 time-window candidates into E1 commits. A candidate matching an
// existing commit by sha prefix only adds evidence; otherwise it joins as a
// new inferred commit.
export function mergeCommits(commits, candidates) {
  const merged = commits.map((c) => ({ ...c, evidence: [...c.evidence] }));
  for (const candidate of candidates) {
    const existing = merged.find(
      (c) => candidate.sha.startsWith(c.sha) || c.sha.startsWith(candidate.sha),
    );
    if (existing) {
      if (!existing.evidence.includes('time-window')) existing.evidence.push('time-window');
      // Prefer the full sha when the candidate carries one.
      if (candidate.sha.length > existing.sha.length) existing.sha = candidate.sha;
      continue;
    }
    merged.push({ ...candidate, evidence: ['time-window'] });
  }
  return merged;
}
