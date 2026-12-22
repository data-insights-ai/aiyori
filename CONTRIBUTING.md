# Contributing

Thank you for helping. This file covers how to submit a change; the rules for
the code itself are in [AGENTS.md](AGENTS.md), and they apply to people and
AI agents alike. Everyone taking part follows the
[code of conduct](CODE_OF_CONDUCT.md).

## Setting up

You need Go, Node.js 26 and `make`; Docker only for the local stack and
the integration tests. `make setup` installs the corepack that runs pnpm
(`tools/corepack`). Then, once:

```sh
gh auth refresh -s read:packages
NODE_AUTH_TOKEN=$(gh auth token) make setup
```

The web app's components, `@data-insights-ai/ui`, come from GitHub
Packages (`web/.npmrc`), which takes a GitHub token with
`read:packages` even to install a public package. The first line adds
that scope to the GitHub CLI's token; a classic personal access token
with `read:packages` in `NODE_AUTH_TOKEN` works the same way. `make
setup` checks the toolchain, installs the web app's and the
documentation's dependencies and the commit-message hook.

While you work, `make check` lints and tests what you changed (3 to
30 s); `make dev` runs the web app on its mocks. Before a commit,
`make lint test` checks everything, as CI does. A single e2e spec
(`make e2e SPEC=…`) may run on a branch while you develop or debug; the
full suites (`make test-integration`, `make test-e2e`) run only on
merged `main` before a release, side by side, and never in a review.
What each kind of test covers: [docs/explanation/testing.md](docs/explanation/testing.md).

## Sign-off and Contributor License Agreement

Every commit must be signed off (`git commit -s`). By signing off you
certify the [Developer Certificate of Origin 1.1](https://developercertificate.org/):
you wrote the change or have the right to submit it.

Before your first contribution is merged, you also agree to the
Contributor License Agreement below, once: add a line
`Your Name <your@address>` to
[`.github/cla-signatures.txt`](.github/cla-signatures.txt), with the name
and address of your `Signed-off-by`, in a signed-off commit of your pull
request. `make lint-commits`, which CI runs, fails on a commit that nobody
in that file signed off. The check is part of this repository
(`internal/changelog`); no outside service gets access to it.

Dependabot's dependency updates are exempt. A commit needs no sign-off
only when all four hold: its author is exactly
`dependabot[bot] <49699333+dependabot[bot]@users.noreply.github.com>`,
its subject is `build(deps): …` (as
[`.github/dependabot.yml`](.github/dependabot.yml) writes it), or the
`build(deps-dev)`, `chore(deps)`, `chore(deps-dev)` or `ci` Dependabot
picks itself for a security update, it changes only the dependency files
of the ecosystems configured there
(`go.mod`, `go.sum`, `package.json`, `pnpm-lock.yaml`, the Dockerfiles,
`deploy/compose/compose.yaml`, the Kubernetes manifests, the workflows),
and every line it changes in them, the lock files aside, differs from
the old line only in a version, a digest or an action's commit: a
Dockerfile's base image, an `image:` of Compose or Kubernetes, a
workflow's `uses:`, a dependency's version or `packageManager` in
`package.json` (never a script or the license), a version in `go.mod`,
whose requirements it may also add or remove. Anyone can set that author, so the check reads the change
itself; any other commit, a step, a script or a setting added on
Dependabot's branch included, is signed off. The exemption replaces
the sign-off, not the review: a Dependabot pull request is reviewed
like any other.

### Contributor License Agreement

This agreement is between you and datAInsights GmbH, which publishes
Aiyori ("we").

1. **Your contributions.** A contribution is any work you submit to this
   repository: code, documentation, translations, tests and the like.
2. **Copyright license.** You grant us and the recipients of software we
   distribute a perpetual, worldwide, non-exclusive, royalty-free,
   irrevocable license to use, reproduce, modify, prepare derivative works
   of, publicly display, publicly perform, sublicense and distribute your
   contributions and such derivative works, under any license we choose,
   including the project's license and commercial licenses.
3. **Patent license.** You grant us and those recipients a perpetual,
   worldwide, non-exclusive, royalty-free, irrevocable license under your
   patent claims that your contribution necessarily infringes, alone or
   combined with the project, to make, have made, use, sell, offer to sell,
   import and otherwise transfer it.
4. **Your rights.** You keep the copyright in your contributions and may
   use them in any other way you like.
5. **What you confirm.** Each contribution is your original work, or you
   have the right to submit it under this agreement; if your employer has
   rights in it, the employer has allowed you to submit it. You will tell
   us if any of this stops being true.
6. **No warranty.** You provide your contributions as they are, without
   warranty of any kind, unless you agree otherwise in writing.
7. **No obligation.** We do not have to use any contribution.

## Commit messages

Commits follow [Conventional Commits 1.0](https://www.conventionalcommits.org/en/v1.0.0/),
because the [changelog](CHANGELOG.md) is written from them at each release.
The rules here are stricter than the specification: the types are fixed,
scopes are lowercase, and `!` and the `BREAKING CHANGE:` footer always come
together. An example:

```text
fix(imports): keep the threads of a channel whose root was deleted

A Mattermost export lists a reply before its deleted root; the import
dropped such threads. It now keeps them under a placeholder root.

Signed-off-by: Ada Lovelace <ada@example.org>
```

- **Type**, by what the change does for the person who runs or uses
  Aiyori:

  | Type | For | In the changelog |
  |---|---|---|
  | `feat` | something people or admins can do that they could not | Added |
  | `fix` | something that did not work as described | Fixed |
  | `perf` | the same, noticeably faster or lighter | Changed |
  | `refactor` | code changed, behaviour not | no |
  | `docs` | documentation only | no |
  | `test` | tests only | no |
  | `build` | the build, the images, dependencies, `deploy/` | no |
  | `ci` | `.github/workflows` | no |
  | `chore` | anything else, such as a release commit | no |
  | `revert` | undoes an earlier commit | Removed |

- **Scope**, optional: the module or area in lowercase (`chat`, `identity`,
  `imports`, `web`, `deploy`, `docs`), with `/` for a part
  (`assistant/billing`).
- **Summary**: what changed, written for the person who reads the
  changelog, not the code: "keep the threads of a channel whose root was
  deleted", not "fix nil check in mapper". No period at the end.
- **Body**: why, after a blank line; the diff shows what.
- **Breaking change**: `!` before the colon (`feat(deploy)!: …`) and a
  footer `BREAKING CHANGE: <what an operator or a client must do>`. It
  comes first in the changelog, whatever the type. A change that breaks
  a client of the last release's public API needs it and ships only in
  a new minor (0.x) or major release
  ([ADR 0033](docs/adr/0033-api-compatibility-and-versions.md));
  `make lint` (`api-breaking`) fails on a REST change oasdiff calls
  breaking when no commit since the last tag that changes `api/` is
  marked; a marker on another commit does not count. Any marked commit
  makes the next release a new minor (0.x) or major.
- **Trailers** stay last: `Signed-off-by` (`git commit -s`) and, for work
  of an AI agent, `Co-Authored-By` and the agent's other trailers.
- **Reverts**: Git's own message (`Revert "…"` with its line "This
  reverts commit <hash>.", with the subject and date in parentheses under
  `revert.reference`), or `revert(scope): …` with a footer `Refs: <hash>`
  or Git's line. A revert of a commit an earlier release shipped is
  listed under Removed, Git's form as "Reverted: <the original
  summary>"; when a commit and its revert fall into the same release, the
  changelog lists neither.
- **Merge commits** (`git merge --no-ff`) keep Git's message
  (`Merge branch '…'`); the changelog ignores them.

`make lint` (`lint-commits`) fails on a commit since the newest release
tag whose message breaks these rules. `make changelog` leaves out any
commit that is not conventional.
`make hooks` installs a commit-msg hook that runs the same check on each
commit as you write it.

## Before you open a pull request

1. Read the parts of `docs/` that [AGENTS.md](AGENTS.md) names for the area you
   change.
2. Run `make lint test`. Both must pass with zero issues.
3. Update the documentation (English only), the OpenAPI contract and the
   web mocks in the same change; new web app texts in English, German
   and Spanish.
4. Keep the pull request to one concern. Explain why in the description; the
   diff shows what.

## Changes written with an AI agent

Welcome, on the same terms as any other. The repository is set up for
it: `AGENTS.md` is the agents' entry point, `.claude/skills/` holds the
workflow for each recurring task (readable as plain Markdown by any
agent), and `.claude/settings.json` adds hooks that format each edited
file and refuse edits of generated code.

- You sign off and so answer for every line, as for your own: read the
  diff before you open the pull request.
- Keep the agent's trailers (`Co-Authored-By` and the like) in the
  commits it wrote.
- Say in the description what you checked yourself beyond `make lint
  test` (a screen looked at, a flow tried on `make dev-up`).
- Do not open pull requests in bulk from one prompt; one concern each.

## Reporting bugs and ideas

Open a GitHub issue. Security problems go through [SECURITY.md](SECURITY.md)
instead.
