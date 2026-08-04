# Node Code Style

- Runtime: Node.js >= 18. ESM only (`"type": "module"`).
- **Zero runtime dependencies.** The collector must be installable anywhere
  without a dependency audit. Prefer `node:` built-ins. A dependency needs a
  written justification in `spec/history.md`.
- Structure: `cli.js` is the only entry with side effects (argv parsing, exit
  codes, stdout). `src/*.js` modules export pure-ish functions; file system and
  child-process access is confined to clearly named functions.
- Parsing functions are pure: events in, extracted data out. No I/O inside
  extractors — this keeps them testable with synthetic fixtures.
- Small modules by domain (`transcript`, `manifest`, `git`, `indexer`), not by
  layer. One module owns one concept.
- Naming: verbs for functions (`buildManifest`, `extractCommits`), nouns for
  data. No abbreviations except `id`, `cwd`, `sha`.
- Early returns over nested conditionals. No classes unless there is real
  state to encapsulate.
- Comments state constraints the code cannot show (format assumptions,
  defensive choices), in English, sparingly.
