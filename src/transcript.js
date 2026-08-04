import { createReadStream } from 'node:fs';
import { createInterface } from 'node:readline';

// Tolerant JSONL reader: malformed lines are counted, never thrown.
export async function readTranscript(filePath) {
  const events = [];
  let badLines = 0;
  const rl = createInterface({
    input: createReadStream(filePath, { encoding: 'utf8' }),
    crlfDelay: Infinity,
  });
  for await (const line of rl) {
    const trimmed = line.trim();
    if (!trimmed) continue;
    try {
      events.push(JSON.parse(trimmed));
    } catch {
      badLines += 1;
    }
  }
  return { events, badLines };
}
