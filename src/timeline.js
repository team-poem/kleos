// Pure timeline builder: events in, ordered display entries out. Rendering
// (colors, truncation) belongs to the CLI.

import { isHumanPrompt, extractCommits } from './manifest.js';

function summarizeToolInput(block) {
  const input = block.input ?? {};
  if (block.name === 'Bash') return input.command ?? '';
  if (input.file_path) return input.file_path;
  if (input.notebook_path) return input.notebook_path;
  if (input.pattern) return input.pattern;
  return '';
}

function assistantTextBlocks(event) {
  const content = event?.message?.content;
  if (!Array.isArray(content)) return [];
  return content.filter((b) => b.type === 'text' && b.text?.trim());
}

export function buildTimeline(events, { includeTools = false } = {}) {
  const entries = [];
  for (const e of events) {
    if (e.isSidechain === true) continue;
    if (isHumanPrompt(e)) {
      entries.push({ time: e.timestamp ?? null, kind: 'human', label: 'user', text: e.message.content });
      continue;
    }
    if (e.type !== 'assistant') continue;
    for (const block of assistantTextBlocks(e)) {
      entries.push({
        time: e.timestamp ?? null,
        kind: 'assistant',
        label: e.message?.model ?? 'assistant',
        text: block.text,
      });
    }
    if (!includeTools) continue;
    for (const block of e.message?.content ?? []) {
      if (block.type !== 'tool_use') continue;
      entries.push({
        time: e.timestamp ?? null,
        kind: 'tool',
        label: block.name,
        text: summarizeToolInput(block),
      });
    }
  }
  for (const commit of extractCommits(events)) {
    entries.push({ time: commit.timestamp, kind: 'commit', label: 'commit', text: commit.sha });
  }
  // ISO timestamps sort lexicographically; entries without one keep their spot.
  return entries.sort((a, b) => (a.time && b.time ? a.time.localeCompare(b.time) : 0));
}
