# How Aiyori is tested

Five kinds of tests, from the fastest to the slowest. The fast ones run
on every change; the slow ones run before every release.

| Kind | Where | Runs |
|---|---|---|
| Unit tests | `*_test.go` beside the code, `*.test.ts(x)` in the web app | `make test`, `make check`, CI on every pull request and push to `main` |
| Repository checks | `internal/checks`, `web/src/test/` | with the unit tests |
| Fuzz tests | `func Fuzz…` in the packages that parse outside input | `make fuzz`, in the release gate |
| Integration tests | `*_integration_test.go`, build tag `integration` | `make test-integration`, in the release gate |
| Browser tests | `web/e2e/*.spec.ts` (Playwright) | `make e2e SPEC=…` for one spec, `make test-e2e` in the release gate |

## Unit tests

Unit tests need no Docker and no network. A Go service is tested through
a harness with fakes for its ports: a store, a clock, another module's
service. Tests are named after the behaviour they show
(`TestAReminderFallsDueOnceAndIsSnoozedOrDone`) and run with `-race`.
Tests wait for events, never for time: no sleeps, and the code's own
timeouts come from configuration or a clock the test moves. A deadline
in a test only catches a hang, far beyond any load: the Go packages' ten
minutes (`GO_HANG` in the Makefile), Vitest's two minutes per test, a
minute for a wait inside one. A test passes or fails the same on an idle
machine and on a busy one; only its time differs.

A whole-program analysis runs none of the code it checks, and the race
detector would make it five times slower and three times larger, past a
CI runner's memory: its file builds only without `-race`
(`//go:build !race`), its package is in `GO_NORACE` (Makefile), and
`make test` runs that package once more without the detector, after the
race suite.

The web app's tests run in Vitest against the feature's mocks, the same ones
`make dev` serves.

## Repository checks

`internal/checks` and `web/src/test/` test the repository itself: package
and folder sizes, the layers and the imports allowed between modules,
SPDX headers, the module list, names in the READMEs that exist, a source
for every generated query, and every text in English, German and
Spanish. A failure names the rule it enforces (AGENTS.md).

## Store contracts

Each store port has one contract test: `<name>test.StoreContract` in a
module, the `contract` package of a core (`chattest/contract`,
`identitytest/contract`), with a sub-package for a large part of it, or
of the assistant. It runs against the
in-memory fake in the unit tests and against PostgreSQL in the
integration tests, so a fake cannot drift from the real store
unnoticed.

## Fuzz tests

Every parser of outside input has a fuzz target: Markdown and mentions,
sign-on answers (OIDC, SAML), SCIM requests, webhook signatures, Zoom
events, Mattermost imports and emoji images. `make fuzz` runs each for
20 seconds; a failing input is saved under the package's
`testdata/fuzz` and replays in every later `go test`.

## Integration tests

They run the adapters against real services: two PostgreSQL clusters,
Redis and S3 (SeaweedFS), all on loopback from `dev/test-services.yaml`
(`make test-services-up`). They cover the stores, migrations and the
rights of each login, the queue, the outbox, an outage of PostgreSQL and
the provisioning of instances.

## Browser tests

Playwright drives the web app on its mocks, on a desktop browser
(Chromium), two phones and the installed app. The visual sweep
(`make web-sweep`) opens every screen at four widths in light and dark,
checks for overflow and axe findings, and writes the screenshots into
`web/screenshots/` for looking at; it compares nothing with earlier
shots.

## When what runs

CI runs lint and unit tests on every pull request
(`.github/workflows/ci.yml`).
The integration, fuzz and browser suites are slower and run before each
release on merged `main`, side by side (`make release-notes`,
`dev/release.sh`), together with the migrations against data seeded by
the previous release. A release ships only when all of them pass for
its commit; a rerun on that commit runs only the suites that have not
passed yet.
While you work on a branch, `make check` runs what your change touches,
and `make e2e SPEC=…` runs one browser spec.
