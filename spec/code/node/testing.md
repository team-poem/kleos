# Testing Rules

- Test runner: built-in `node:test` (`npm test` runs `node --test test/`).
  No test framework dependencies.
- **Fixtures are synthetic only.** Never commit real transcript lines — they
  contain private data. Construct minimal JSONL events by hand in fixtures.
- Every extractor behavior gets a fixture case: commit SHA extraction, human
  prompt detection, remote URL normalization, tolerant parsing of garbage
  lines, unknown event passthrough.
- When a real-world transcript reveals a new shape, reproduce it as a
  synthetic fixture first, then fix the extractor.
- Run `npm test` before every commit that touches `src/` or `cli.js`.
