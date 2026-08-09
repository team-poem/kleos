# Joining a kleos team archive

Kleos records why your code looks the way it does. Git says what changed; the
reasoning lives in the agent session that produced it. This is what a new
teammate needs to do to join an archive that already exists.

Ask whoever set it up for two things: the **store url** and the **viewer url**.

## Setup

```
go install github.com/team-poem/kleos@latest

kleos init --store '<store-url>' --viewer '<viewer-url>'
kleos index --all
```

`init` creates `~/.kleos/archive`, saves the two urls to `~/.kleos/config.json`,
and installs a `prepare-commit-msg` hook in the current repo so new commits
carry an `Agent-Session:` trailer. Run `kleos init` again inside every repo you
want the hook in — it never overwrites another tool's hook.

`index --all` reads `~/.claude/projects/**.jsonl` and writes one manifest per
session. Nothing leaves your machine yet.

If the store is S3-compatible, the usual AWS environment applies —
`AWS_ACCESS_KEY_ID` / `AWS_SECRET_ACCESS_KEY`, or a profile in
`~/.aws/credentials` selected with `AWS_PROFILE`. Kleos never stores
credentials itself.

## Sharing your sessions

```
kleos redact          # build the shareable copies
kleos redact --audit  # prove no known secret pattern survived
kleos sync            # upload redacted.jsonl + a path-masked manifest
```

Then leave the pipeline running:

```
kleos watch
```

`watch` indexes, redacts and syncs whatever changes, and keeps running through
failures. Most people start it once and forget it.

What can be uploaded is deliberately narrow:

- The original transcript has **no upload path in the code at all**.
- Only `redacted.jsonl` and a manifest with home paths masked are sent.
- Sync is fail-closed: no redaction, stale rules, or a redacted copy older
  than its source means the session is skipped, not uploaded. `kleos sync`
  prints what it skipped and why.

Read the audit output before your first sync. If it reports residue, the
pattern is missing from the redaction rules — file it rather than editing the
copy by hand.

## Reading a teammate's session

```
kleos serve --store          # the store from your config
```

The viewer opens on `http://127.0.0.1:4747` with the same routes as your own
archive, so links work for everyone:

| route | what it answers |
|---|---|
| `/` | which sessions exist, newest first |
| `/s/<session>` | the conversation, `?tools=1` to include tool calls |
| `/c/<sha>` | which session produced this commit |
| `/pr/<org>/<repo>/<n>` | which sessions produced this pull request |

A commit link is graded: **confirmed** comes from the session's own `git
commit` output or the trailer, **inferred** from a repo/branch/time-window
overlap. Treat inferred links as a lead, not proof.

Sessions in a store show the redacted copy. Your own archive shows the
original, and only on the machine that has it — a teammate's page will say the
conversation is not available here rather than invent one.

## Putting the record in a pull request

```
kleos pr-comment 159                 # print the comment
kleos pr-comment 159 --post          # publish it with the gh cli
```

It renders markdown linking the sessions behind that PR, plus their confirmed
commits. `--post` shells out to `gh`, so it uses the auth you already have. It
prints and stops by default: publishing into someone else's PR is an explicit
act.

A PR is only found when the session recorded a `pr-link` event, which is what
the harness writes when a PR is opened from the conversation.

## When something looks wrong

**A PR or commit link is missing.** The index is a derived file; rebuild it
with `kleos index --all`. Anything added to the index after your archive was
first built (PR reverse lookup, for one) only appears after a full rescan.

**Links disappear again, or watch reports a missing writer compatibility
signal.** A `kleos watch` from an older binary can keep rewriting `index.json`
in the old shape. Stop every running `kleos watch`, upgrade Kleos, run
`kleos index --all` once with the upgraded binary, then restart `kleos watch`.
Do not delete or hand-edit the archive: the full index is derived and the
explicit rebuild restores it from the local manifests and transcripts.

**`kleos sync` skips everything.** Read the reason it prints. "stale rules"
means the redaction rules moved — run `kleos redact` again. "redacted copy is
older than the source" is normal for a session you are still in; it syncs once
you stop typing.

**The viewer is empty.** `kleos serve` without `--store` shows your own
archive. With `--store` it shows the team's — and a store nobody has synced to
is legitimately empty.
