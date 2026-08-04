// Pure extractors: events in, manifest out. No I/O here (see spec/code/node/style.md).

const EDIT_TOOLS = new Set(['Edit', 'Write', 'MultiEdit', 'NotebookEdit']);

function textOfToolResult(content) {
  if (typeof content === 'string') return content;
  if (Array.isArray(content)) {
    return content
      .map((block) => (typeof block === 'string' ? block : block?.text ?? ''))
      .join('\n');
  }
  return '';
}

function contentBlocks(event) {
  const content = event?.message?.content;
  return Array.isArray(content) ? content : [];
}

export function extractTitle(events) {
  for (const e of events) {
    if (e.type === 'ai-title') return e.aiTitle ?? e.title ?? null;
    if (e.type === 'summary' && e.summary) return e.summary;
  }
  return null;
}

// A shell command may change directory before committing ("cd /x && git commit"),
// so the event's cwd alone can misattribute the commit's repo. Take the first
// `cd <path>` in the command as the effective working directory.
export function effectiveCommandCwd(command, eventCwd) {
  const m = (command ?? '').match(/(?:^|&&|;|\|\|)\s*cd\s+("([^"]+)"|'([^']+)'|[^\s;&|]+)/);
  if (!m) return eventCwd ?? null;
  let dir = m[2] ?? m[3] ?? m[1];
  if (dir.startsWith('~')) return dir; // resolved later against homedir by the caller's fs layer
  if (!dir.startsWith('/') && eventCwd) return `${eventCwd}/${dir}`;
  return dir;
}

// E1 evidence: a Bash tool_use running `git commit`, whose tool_result echoes
// the "[branch sha] subject" line. Confirmed-link quality, retroactive.
export function extractCommits(events) {
  const commitToolUses = new Map();
  for (const e of events) {
    if (e.type !== 'assistant') continue;
    for (const block of contentBlocks(e)) {
      if (block.type === 'tool_use' && block.name === 'Bash'
          && /\bgit\b[^\n]*\bcommit\b/.test(block.input?.command ?? '')) {
        commitToolUses.set(block.id, {
          cwd: effectiveCommandCwd(block.input.command, e.cwd),
        });
      }
    }
  }
  const commits = [];
  const seen = new Set();
  for (const e of events) {
    if (e.type !== 'user') continue;
    for (const block of contentBlocks(e)) {
      if (block.type !== 'tool_result' || !commitToolUses.has(block.tool_use_id)) continue;
      const { cwd } = commitToolUses.get(block.tool_use_id);
      const text = textOfToolResult(block.content);
      for (const m of text.matchAll(/\[[^\[\]\n]*?\b([0-9a-f]{7,40})\]/g)) {
        if (seen.has(m[1])) continue;
        seen.add(m[1]);
        commits.push({ sha: m[1], evidence: ['bash-output'], cwd, timestamp: e.timestamp ?? null });
      }
    }
  }
  return commits;
}

export function extractPrs(events) {
  const prs = [];
  const seen = new Set();
  for (const e of events) {
    if (e.type !== 'pr-link') continue;
    const number = e.number ?? e.prNumber ?? e.pr?.number ?? null;
    const url = e.url ?? e.prUrl ?? e.pr?.url ?? null;
    const key = url ?? String(number);
    if (!key || seen.has(key)) continue;
    seen.add(key);
    prs.push({ number, url });
  }
  return prs;
}

export function extractFilesTouched(events) {
  const files = new Set();
  for (const e of events) {
    if (e.type !== 'assistant') continue;
    for (const block of contentBlocks(e)) {
      if (block.type !== 'tool_use' || !EDIT_TOOLS.has(block.name)) continue;
      let path = block.input?.file_path ?? block.input?.notebook_path;
      if (!path) continue;
      if (e.cwd && path.startsWith(`${e.cwd}/`)) path = path.slice(e.cwd.length + 1);
      files.add(path);
    }
  }
  return [...files].sort();
}

export function isHumanPrompt(event) {
  return event.type === 'user'
    && typeof event.message?.content === 'string'
    && event.isSidechain !== true
    && event.isMeta !== true;
}

export function buildManifest(events, { sessionId, sourcePath, resolveRepo }) {
  const branches = new Set();
  const models = new Set();
  const versions = new Set();
  const cwdCounts = new Map();
  const usage = { inputTokens: 0, outputTokens: 0 };
  let humanPrompts = 0;
  let toolCalls = 0;
  let subagentEvents = 0;
  let tMin = null;
  let tMax = null;

  for (const e of events) {
    if (e.gitBranch) branches.add(e.gitBranch);
    if (e.version) versions.add(e.version);
    if (e.isSidechain === true) subagentEvents += 1;
    if (e.cwd) cwdCounts.set(e.cwd, (cwdCounts.get(e.cwd) ?? 0) + 1);
    if (e.timestamp) {
      if (tMin === null || e.timestamp < tMin) tMin = e.timestamp;
      if (tMax === null || e.timestamp > tMax) tMax = e.timestamp;
    }
    if (isHumanPrompt(e)) humanPrompts += 1;
    if (e.type === 'assistant') {
      if (e.message?.model) models.add(e.message.model);
      const u = e.message?.usage;
      if (u) {
        usage.inputTokens += u.input_tokens ?? 0;
        usage.outputTokens += u.output_tokens ?? 0;
      }
      for (const block of contentBlocks(e)) {
        if (block.type === 'tool_use') toolCalls += 1;
      }
    }
  }

  // Most frequent cwd stands in for the session's repo; worktrees of the same
  // repo converge through the canonical id anyway (spec 4-4).
  const mainCwd = [...cwdCounts.entries()].sort((a, b) => b[1] - a[1])[0]?.[0] ?? null;
  const canonicalId = resolveRepo ? resolveRepo(mainCwd) : null;

  // Commits are attributed per commit: the repo of the command's effective cwd
  // wins over the session-dominant repo (a session can commit to many repos).
  const commits = extractCommits(events).map(({ cwd, ...commit }) => ({
    ...commit,
    repo: (resolveRepo ? resolveRepo(cwd) : null) ?? canonicalId,
  }));

  return {
    schemaVersion: 1,
    sessionId,
    title: extractTitle(events),
    repo: { canonicalId, subpath: null },
    cwd: mainCwd,
    branches: [...branches].sort(),
    timeRange: [tMin, tMax],
    models: [...models].sort(),
    usage,
    commits,
    prs: extractPrs(events),
    filesTouched: extractFilesTouched(events),
    counts: { humanPrompts, toolCalls, subagentEvents },
    harnessVersions: [...versions].sort(),
    source: { path: sourcePath ?? null },
    redaction: { applied: false, rulesVersion: null, hits: 0 },
  };
}
