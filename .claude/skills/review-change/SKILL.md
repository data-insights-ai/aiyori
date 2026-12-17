---
name: review-change
description: Review an Aiyori change before merge against AGENTS.md, the ISO 25010 maintainability rules, the ISO 27001 controls and modern Go, and end with SHIP or findings. Use before every merge.
---

# Review a change

Review the diff against the merge base (`git diff main...HEAD`), not the
whole repository. Read the parts of `docs/` that AGENTS.md names for the
touched areas first. For the maintainer's own change, run `make lint test`
yourself and cite the result; never run `make test-integration` or
`make test-e2e` in a review.

## A change from outside

A fork pull request, or any change whose author is not the maintainer,
is read, never run: building, testing, linting or `make dev` would run
its Makefile, tests, package scripts and hooks with your credentials.

- Fetch it without checking it out into a working tree you run
  commands in (`git fetch origin pull/<n>/head:pr-<n>`, then
  `git diff main...pr-<n>`).
- First list what it changes in `.claude/`, `Makefile`, `dev/`,
  `deploy/`, `tools/`, `.github/` and the `scripts` of every
  `package.json`. Any such change is the first finding to settle with the
  maintainer before anything else.
- Rely on CI for lint, tests and `api-breaking`: a pull request runs on
  `pull_request` with a read-only token and no secrets. Cite its result;
  without a green run the result is `FINDINGS`.
- No visual check from your machine; use the screenshots CI or the
  author attached.

Check what the diff touches:

1. **Correctness.** Does it do what the task says? Edge cases, errors,
   transactions (is the outbox message in the same transaction?).
   Concurrency: a check that guards an invariant (the last way in, the
   last admin) locks before it reads what it decides on; list every path
   that changes the same state and check that all of them take the locks
   in one order, against each other and against sign-in. A test of a race
   must force the overlap (`testdb.AwaitLockWait`), fail without the
   lock, and fail fast instead of hanging.
2. **Security (ISO 27001, `docs/explanation/security.md`).** Permission
   checked in the service? Tenant and channel scope from the verified
   session? Input validated? No secret, key or message content in logs? New
   network path covered by mTLS and the compose hardening test?
3. **Maintainability (ISO 25010; `make lint` enforces the measurable limits).** Module
   boundaries, dependency direction, file and function sizes, names,
   comments that only say why, no util packages. Structure: a module's root
   holds only the service facade, its ports, errors and events, and a
   core's root (chat, identity, notify) only its `Kernel`, shared types,
   ports, errors and events; each further domain is its own part whatever
   its file count, and an operation that composes a transaction across
   parts is a part of its own. Check every touched package for a second
   domain, and for a parent that imports its own part. Placement: is every new or
   moved file in the folder of its domain, not next to the code it
   touches, and does every touched folder's name still describe all it
   holds? A name of a kind of code
   (`hooks`, `utils`, `components`, `shared`) or a folder grown by a second
   domain without the split in this change is a finding. Does the
   change add a second implementation of something that exists (an outside
   client, a signed delivery, sealing, a limiter, an escaper, a worker
   loop)? Each is a finding.
4. **Go.** Current language and library features of the `go.mod` version
   (load `modern-go-guidelines:use-modern-go` when available), errors
   wrapped with `%w`, contexts passed through, no goroutine without an end.
5. **Contract and mocks.** OpenAPI changed first, generated code up to date,
   web mock changed. A client of the last release still works (ADR 0033):
   `make api-breaking` covers REST; check MCP tools, webhook and
   slash-command payloads, the A2A card and shares federation by hand. A
   break is marked `!` with `BREAKING CHANGE:` in its commit.
6. **Tests.** Behaviour tested, fast, no sleeps; integration tests for new
   adapters.
7. **Docs and tasks.** Docs rewritten to the current state, the finished
   ticket deleted, nothing appended beside outdated text.
8. **Visual check.** For a change of the web app, see the section below.

## Visual check

Take screenshots of every screen the change touches, against the mock
dev server (`make dev`): desktop (1440 px) and
phone (390 px), light and dark. Look at each in crops at full size and go
through the list in `docs/explanation/frontend.md` (Visual check): gaps,
alignment, a 44 px hit area for every control on a touch screen, nothing overlapping or cut
off, one title and no navigation or action twice, sentences in the body
font. Each miss is a finding with the screen and the crop.

## Result

End with exactly one of:

- `SHIP` and one sentence why, or
- `FINDINGS` and a numbered list, most severe first, each with file:line,
  what is wrong, and what breaks because of it.
