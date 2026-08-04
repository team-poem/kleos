# Error Handling Rules

## Tolerant reader (parser layer)

The transcript format is an undocumented internal format. Therefore:

- A malformed JSONL line never fails a session — count it and continue.
- Unknown event types and fields pass through untouched.
- Extraction failures degrade to zero values in the manifest, never abort.
  Manifests are regenerable; the original transcript is the source of truth.

## Best-effort evidence (gitx)

- Every git call returns zero values on any failure (missing dir, no remote,
  timeout). Inferred links degrade gracefully; they never error.

## Fail-closed (sharing layer)

- `syncer.Eligible` refuses upload without proof: redaction applied, current
  rules version, redacted copy newer than the source. Absence of proof means
  stop. The original transcript has no upload code path at all.

## CLI surface

- Expected failures return an error from the command func; `main` prints one
  line to stderr and exits 1. No stack traces for expected cases.
- The watch daemon logs a failed cycle and keeps running.
