---
name: fix-bug
description: Fix a bug in Aiyori - reproduce it as a failing unit test first, fix the cause in the layer that owns it, and commit as fix(scope) phrased for the user. Use for any report that something does not work as described, from an issue, a failing check or a review finding.
---

# Fix a bug

1. **Find the owner.** Which module, core part or web feature owns the
   behaviour (`docs/reference/folder-structure.md`). The fix goes there,
   not into a caller that works around it.
2. **Reproduce in a unit test.** Write the test that fails for the
   reported reason before changing code, in the owner's package: a Go test
   with the package's in-memory fakes (`<name>test`), a Vitest test with
   the feature's mocks. Run only it:
   `make test-go PKG=./internal/<pkg>/... RUN=TestName` or
   `make test-web FILES=src/features/<feature>/<file>.test.tsx`.
   A bug only a database shows gets an integration test
   (`-tags integration`), written and compiled here, run on merged `main`.
   A bug of a race forces the overlap (`testdb.AwaitLockWait`), never a
   sleep.
3. **Fix the cause.** The smallest change that makes the test pass and
   keeps every rule (`AGENTS.md`). When the fix changes the API, follow
   `add-endpoint`; when other screens must see it, `add-realtime-event`.
4. **Look for siblings.** Search for the same mistake elsewhere
   (`git grep`) and fix those in the same branch.
5. **Commit** as `fix(<scope>): <what works again, for the user>`, the
   cause in the body (`CONTRIBUTING.md`, Commit messages).

## Done when

The new test failed before the fix and passes after it, and `make lint
test` passes.
