# Testing Rules

- Standard `testing` package, `go test -race ./...` before every commit that
  touches Go files.
- **Fixtures are synthetic only.** Never commit real transcript lines — they
  contain private data. Construct minimal events as `transcript.Event` maps
  (JSON numbers are `float64`).
- Every extractor behavior gets a case: commit sha pairing, cd-prefix cwd,
  human prompt detection, remote normalization, tolerant parsing, evidence
  grading/merging, redaction layers, sync eligibility, viewer escaping.
- The viewer is tested through `httptest` including an XSS fixture
  (`<img onerror>` in a session title must render escaped).
- When a real-world transcript reveals a new shape, reproduce it as a
  synthetic fixture first, then fix the extractor.
