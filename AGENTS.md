# Agent instructions

Rules for everyone who changes this repository, people and AI agents.
`CLAUDE.md` only includes this file. What the product is: `README.md`; how
it is built: `docs/explanation/architecture.md`. Read more only for the
area you change (table below).

## Commands

| Command | When |
|---|---|
| `make check` | while you work: lint and unit tests of what changed against `main` |
| `make lint test` | before every commit; CI runs the same |
| `make generate` | after changing `api/core.yaml`, `api/modules/*.yaml` or SQL queries and migrations; commit the output |
| `make docs` | after changing `docs/`, an API description or `deploy/OPERATIONS.md` |
| `make e2e SPEC=e2e/<name>.spec.ts` | one browser spec while you develop or debug |
| `make help` | everything else |

The full suites (`make test-integration`, `make test-e2e`) run only on
merged `main` before a release, side by side, and never on a branch or
in a review. Run tools through
`go tool -modfile=tools/go.mod <tool>`, never a global one.

## Work

1. Open work is in `tasks/` (`in-progress` first); its "Done when" is the
   acceptance test. `BACKLOG.md` is postponed on purpose: not without a
   decision.
2. Use the skill for the task (`.claude/skills/`, plain Markdown), and
   `review-change` before every merge.
3. Finishing a ticket deletes its file in the same commit; a changed plan
   rewrites it. No status notes, logs or hand-off files.
4. A gap in your own work (a missing operation, test or text) is fixed in
   the same branch. New tickets only for an agreed split; what belongs
   in rho-kit or the design system is an issue in its repository.
5. Commits: Conventional Commits, signed off (`git commit -s`), summary
   for the person who runs or uses Aiyori (`CONTRIBUTING.md`).

## Read before you change

| You change | Read first |
|---|---|
| a module | its `README.md`, `docs/adr/0018-feature-modules.md` |
| the folder layout | `docs/reference/folder-structure.md` |
| the API | the fragment `api/modules/<name>.yaml` or `api/core.yaml`, `docs/adr/0003-api-contract.md` |
| identities, certificates, keys, audit, personal data | `docs/explanation/security.md` |
| AI assistants or billing | `docs/explanation/assistants.md` |
| message bodies (search, previews, export, AI) | `docs/adr/0006-end-to-end-encryption.md`: only through the `BodyReader` port |
| the web app | `docs/explanation/frontend.md` |
| the documentation | `docs/README.md`; a new page goes into `docs/.vitepress/nav.ts` |
| deployment | `deploy/OPERATIONS.md` |

## Rules

`make lint` and `make test` check most rules; a failure names the rule.
These are the ones no tool checks:

- **AI first.** Every function of the web app is an API operation, usable
  with an API key and through MCP. Only what creates or restores access
  (keys, invitations, sessions) needs a browser session (ADR 0009).
- **Contract first.** An API change updates the contract, the generated
  code and the owning feature's mocks (`web/src/features/<f>/mocks/`)
  together.
- **Realtime.** The browser never polls; an event carries identifiers and
  the client refetches.
- **Modules** read only their own schema and call other modules'
  services. A port is defined where it is used, as narrow as that use.
- **Structure.** A file goes into the package or folder of its domain,
  not next to the code it touches. A folder is named after its domain,
  never after a kind of code (`hooks`, `utils`, `helpers`, `components`,
  `shared`). A sub-folder builds on its parent; the parent and everyone
  else reach it through its entry (the package's API, `index.ts`). A
  change that would bring a second domain into a folder or pass its size
  limit splits it first, in its own commit; restructuring is never a
  later ticket.
- **Reuse before you write.** Search for the client, limiter, sealing
  helper, escaper or worker loop that exists
  (`docs/reference/folder-structure.md`); a second one is a finding.
- **Migrations are expand-only**: the previous release runs on the new
  schema (`add-migration`).
- **Texts** of the web app in English, German and Spanish (formal); the
  handbook (`docs/`) in English only. WCAG 2.2 AA.
- **Dependencies** once a release is 7 days old; a security fix at once,
  after checking its diff and publisher. Our own rho-kit, rho-llm,
  rho-mclock and the design system (`@data-insights-ai/ui`) are exempt.
- **The public API stays compatible** (ADR 0033): REST, MCP tools,
  webhook and slash-command payloads, the A2A card and shares
  federation. A break is marked `!` with `BREAKING CHANGE:` on its commit
  and ships only in a new minor (0.x) or major; a patch never breaks.
  Internal formats change in place; the schema keeps its own rule.
- **Replace, do not append**: docs, tickets and comments say the current
  state.
- **Tests are fast and plain**: no sleeps, unit tests without Docker.
  The call goes on its own line, then the check: `got, err := f(...)`
  and `if err != nil || !want(got) {`, not both in one `if`.
  A test waits for events, not for time; the code's own timeouts come
  through configuration or a clock the test moves. A deadline in a test
  only catches a hang: no test depends on how busy the machine is.
- **Comments** say why.

## Boundaries

- Never commit a secret, key, certificate or `.env`; local secrets live
  in the gitignored `deploy/compose/.state/`.
- Never weaken `deploy/compose/compose.yaml` to make something work;
  change the ADR first (`hardening_test.go`).
- Never edit generated files (`*.gen.go`, `*.gen.ts`, `postgres/gen/`,
  `api/openapi.yaml`, `sqlc.yaml`, `web/public/llms.txt`).
- Missing infrastructure belongs in [rho-kit](https://github.com/bds421/rho-kit):
  an issue there, and a workaround only with a comment naming it.
- No Python. Worktrees only under `.worktrees/<branch>`.
