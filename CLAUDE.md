# CLAUDE.md

This file tells AI coding agents which project documents to read before making
changes. Prefer reading the smallest relevant document instead of loading a
large guide end-to-end.

## Product Context

- For project explanation, product scope, requirements, user scenarios, MVP
  decisions, milestones, or behavior that needs product context, read
  `spec/prd.md`.
- For the full authoritative MVP spec (data design, join logic, component
  specs, UI prototype), read `spec/kleos-mvp-spec.html`. Read it only when
  `spec/prd.md` is not detailed enough for the task.

## Code Rules

The implementation is Go (rewritten from the JS MVP on 2026-08-04). Guidance
is split under `spec/code/go/`. Read the relevant file for the task:

- When creating or editing packages, functions, CLI commands, or project
  structure, read `spec/code/go/style.md`.
- When designing error handling, parser tolerance, exit codes, or user-facing
  messages, read `spec/code/go/errors.md`.
- When writing or changing tests and fixtures, read
  `spec/code/go/testing.md`.

## Default Behavior

- Do not read every document by default.
- Before writing code, classify the task type and read the matching spec first.
- If a change spans multiple concerns, read each relevant focused document.
- If the work reveals another affected area while implementing, pause and read
  the additional document for that area before continuing.

## Spec Reference Disclosure

Before writing or editing code, the agent must announce which spec documents
it is consulting and why — the document path(s), the section(s) applied, and a
one-line reason. State it in plain prose, then write the code. Do not
paraphrase the whole document. After coding, mention if any rule turned out to
be in tension with the change.

## Language Convention

- All code, identifiers, comments, and error messages are written in English.
- Korean is used only for communication between the user and the agent, and in
  `spec/history.md` entries.

## Development History

- After completing a task, append a development record to `spec/history.md`.
- An entry summarizes the development process, not just a one-line changelog.
  Include the date, the goal, the steps taken, measurements or results, issues
  encountered, decisions made, and any interface contract that carries into the
  next step.
- Keep entries factual but with enough context that a future reader can
  understand why the work was done.

## Privacy Rule (project-specific)

- Real Claude Code transcripts contain private data. Never commit real
  transcript content, real manifests, or `~/.kleos` output into this
  repository. Tests use synthetic fixtures only.
