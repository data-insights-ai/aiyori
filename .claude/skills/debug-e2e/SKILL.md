---
name: debug-e2e
description: Debug a failing Aiyori Playwright spec or CI run - run the one spec beside other worktrees, read its trace, and decide whether the app or the spec is wrong. Use when an end-to-end test, the web sweep or a CI job fails.
---

# Debug a failing end-to-end spec or CI job

1. **CI first.** `gh run view --log-failed` names the job and step. Each
   job is a make target (`.github/workflows/ci.yml`); run that target
   locally. A Go or web unit test failing only in CI is usually order or
   timing: run it with `-count=3 -shuffle=on` or
   `make test-web FILES=<file>` a few times.
2. **One spec.** `make e2e SPEC=e2e/<name>.spec.ts` (add
   `PROJECT=phone` for one project). It starts its own mock server on free
   ports, so it runs beside another worktree's suite; it builds the
   installable app only for `pwa.spec.ts`, and the app on its mocks under
   the served policy only for `policy.spec.ts`.
3. **Read the failure.** The guard in `e2e/test.ts` fails a spec on a
   console error, a refused request or an axe finding: that is a bug in
   the app (`fix-bug`), not the spec. Open the trace with
   `cd web && ../tools/corepack/node_modules/.bin/corepack pnpm exec playwright show-trace test-results/<dir>/trace.zip`.
4. **Fix the right side.** The app is wrong when a person could not do
   the action. The spec is wrong when it depends on how the page is
   built: change it to find by role and name, wait for the outcome, and
   reach the action through its helper (`docs/explanation/frontend.md`,
   End-to-end tests). Never add a sleep, a retry or a longer timeout.
   A test whose cause is not found the same day goes on
   `web/e2e/quarantine.json` (day and reason) until it is fixed, at most
   30 days.

## Done when

The spec passes three times in a row (`make e2e SPEC=… REPEAT=3`) and
`make lint test` passes.
