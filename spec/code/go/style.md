# Go Code Style

- Go >= 1.25, **standard library only** — the collector must be installable
  anywhere without a dependency audit. A dependency needs a written
  justification in `spec/history.md`.
- `main.go` is a stub calling `cli.Execute`. `internal/cli` is the only
  package with CLI side effects (argv, stdout, exit codes).
- Packages by domain, not layer: `transcript`, `manifest`, `gitx`, `join`,
  `archive`, `redact`, `syncer`, `timeline`, `viewer`, `watcher`. One package
  owns one concept.
- Extractors are pure: events in, data out. File system and subprocess access
  is confined to `archive`, `gitx`, and the I/O halves of `redact`/`syncer`.
- Transcript events stay schemaless (`map[string]any` behind
  `transcript.Event`) — the format is not ours to pin down. Typed structs are
  for data we own (manifest, index) and their JSON must stay byte-compatible
  with schema v1 archives.
- `gofmt` and `go vet` clean; tests run with `-race`.
