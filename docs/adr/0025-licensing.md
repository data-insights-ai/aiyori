# 0025 Licensing

## Context

Running Aiyori for others is datAInsights GmbH's business; an
organization that runs it for itself gives accounts to guests and
customers. The design system `@data-insights-ai/ui` is not meant for
other companies' products.

## Decision

- **Products: PolyForm Internal Use License 1.0.0**, the text unchanged,
  with one additional permission below it in `LICENSE`: giving external
  people, such as customers, partners or guests, accounts in a workspace
  an organization runs for its own business counts as use for its
  internal business purposes. Operating, hosting, installing or
  reselling Aiyori for another organization needs a commercial license
  from datAInsights GmbH. Everywhere Aiyori describes itself (README, the
  product page, the API's `info`) it says: source-available under the
  PolyForm Internal Use License: an organization may use, modify and
  self-host it for itself; running it for others needs a commercial
  license.
- **SPDX:** `LicenseRef-PolyForm-Internal-Use-1.0.0`
  (`internal/checks.License`).
- **Design system: its own license.** It may be used, copied and changed
  to build, run and distribute datAInsights products and changed
  versions of them, nothing else; its names and logos are not licensed.
- **Contributions under a CLA.** Every commit is signed off (DCO 1.1) by
  someone who signed the Contributor License Agreement in
  `CONTRIBUTING.md`, which grants datAInsights the right to license
  contributions under any license, commercial ones included.
  `make lint-commits` checks it against `.github/cla-signatures.txt`;
  exempt are only commits by Dependabot's exact author with a
  `build(deps)`, `build(deps-dev)` or `ci` subject that change only
  dependency files, and in them, lock files aside, only versions and
  digests; they are still reviewed.

## Consequences

- Nobody but datAInsights may distribute Aiyori, changed or not; a
  contribution reaches the project through a pull request under the CLA.

## Alternatives

- **Apache 2.0**: anyone may run Aiyori as a service for others.
- **AGPL-3.0**: anyone may run it as a service if they publish changes.
- **Elastic License 2.0**: allows running it for a customer.
- **Functional Source License**: forbids only a competing use, so
  reselling installations is allowed, and after two years everything
  becomes Apache 2.0 or MIT.
- **PolyForm Shield**: what competes with the licensor is decided case
  by case.
- **A CLA bot**: needs repository access or write rights on forks.
