# Error Handling Rules

## Tolerant reader (parser layer)

The transcript format is an undocumented internal format. Therefore:

- A malformed JSONL line never throws — count it and continue.
- An unknown event type or field is preserved/ignored, never an error.
- Extraction failures degrade to `null`/empty fields in the manifest, never
  abort a session. The original transcript is the source of truth; manifests
  are regenerable.

## Fail-closed (sharing layer, future M3)

- Anything that uploads or shares data refuses to proceed unless redaction is
  verified. Absence of proof means stop.

## CLI surface

- Expected failures (bad arguments, missing directories) print a one-line
  English message to stderr and exit with code 1. No stack traces.
- Unexpected failures may crash with a stack trace — do not swallow them.
- Warnings (bad lines, unreadable sessions) are summarized in the final stats,
  not spammed per line.
