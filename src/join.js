// Evidence merge rules (spec §5): E1/E3 make a confirmed link, E2 alone makes
// an inferred link. Pure function — git access happens in the caller.

const CONFIRMED_EVIDENCE = new Set(['bash-output', 'trailer']);

export function isConfirmed(commit) {
  return commit.evidence.some((e) => CONFIRMED_EVIDENCE.has(e));
}

// Grades a time-window candidate for a session (spec §5):
// - its Agent-Session trailer names this session  -> confirmed ('trailer')
// - its trailer names a different session          -> not ours, drop it
// - no trailer                                     -> inferred ('time-window')
export function gradeCandidate(sessionId, candidate) {
  const trailers = candidate.trailerSessions ?? [];
  if (trailers.includes(sessionId)) return ['trailer', 'time-window'];
  if (trailers.length > 0) return null;
  return ['time-window'];
}

// Merges graded candidates into E1 commits. A candidate matching an existing
// commit by sha prefix only adds evidence; otherwise it joins as a new commit.
export function mergeCommits(commits, candidates) {
  const merged = commits.map((c) => ({ ...c, evidence: [...c.evidence] }));
  for (const { trailerSessions, evidence = ['time-window'], ...candidate } of candidates) {
    const existing = merged.find(
      (c) => candidate.sha.startsWith(c.sha) || c.sha.startsWith(candidate.sha),
    );
    if (existing) {
      for (const e of evidence) {
        if (!existing.evidence.includes(e)) existing.evidence.push(e);
      }
      // Prefer the full sha when the candidate carries one.
      if (candidate.sha.length > existing.sha.length) existing.sha = candidate.sha;
      continue;
    }
    merged.push({ ...candidate, evidence });
  }
  return merged;
}
