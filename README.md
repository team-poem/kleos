<p align="center">
  <img src="https://raw.githubusercontent.com/team-poem/kleos/main/assets/banner.svg" alt="KLEOS — κλέος. deeds vanish; the record endures. Agent session provenance." width="100%">
</p>

# kleos

> κλέος — deeds vanish; the record endures.

**Agent session provenance.** When AI agents write most of your code, the *why*
lives in the conversation, not the commit message. Kleos collects your agent
sessions (Claude Code transcripts first), maps them to repos/commits/PRs,
redacts secrets, and lets your team jump from any commit or PR straight to the
original conversation that produced it.

- `kleos index` — scan and index local agent transcripts
- `kleos show <commit|pr|session>` — open the session behind a commit
- `kleos sync` — share redacted sessions with your team

**Status:** placeholder release — MVP under active development (2026).
Originals never leave your machine; only redacted copies are shared.
