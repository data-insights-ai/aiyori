# Aiyori

[![CI](https://github.com/data-insights-ai/aiyori/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/data-insights-ai/aiyori/actions/workflows/ci.yml)
[![License: PolyForm Internal Use](https://img.shields.io/badge/license-PolyForm%20Internal%20Use-blue)](LICENSE)
[![Website](https://img.shields.io/badge/website-data--insights--ai.github.io%2Faiyori-blue)](https://data-insights-ai.github.io/aiyori/)

Aiyori is an AI-first team chat. People and AI assistants work in the same
channels, threads and direct messages. An assistant answers when you mention
it, can follow a channel, and does personal work for you through slash
commands such as `/catchup`. You decide which key pays for each kind of use.

<p>
  <img src=".github/screenshots/channel.png" alt="A channel in Aiyori with a thread open beside it, in which the assistant Scout answers a question" width="78%">
  <img src=".github/screenshots/thread-phone.png" alt="The same thread on a phone" width="20%">
</p>

Aiyori is also an example of building a Go and React product together with
AI agents: its structure, its checks and its agent instructions show how. The
ideas are free to reuse; the code itself is under the license below.

Status: 0.x, in production at datAInsights. The public API stays
compatible within a minor release and follows the rules of
[ADR 0033](docs/adr/0033-api-compatibility-and-versions.md).

## The name

*Ai* (会い, meeting, and AI) and *yori* (寄り, coming together), after
*yoriai* (寄合), the village assembly where everyone talks until they agree.
In Aiyori, people and AI meet and decide together.

## Stack

- Go backend on [rho-kit](https://github.com/bds421/rho-kit) and
  [rho-llm](https://github.com/bds421/rho-llm), the maintainers' own
  libraries
- React + TypeScript frontend with TanStack Router and Query, realtime through
  Centrifuge
- PostgreSQL, Redis, Caddy; Docker Compose for a single server, or
  Kubernetes (Kustomize)
- Mutual TLS between all services, with an internal CA

## Quick start

You need Go 1.27, Node.js 24 with corepack, `make` and the GitHub CLI
(`gh`); Docker with Compose and buildx for the stack. The design system
comes from GitHub Packages, which takes a token with `read:packages` even
for a public package; the first line adds that scope to the GitHub CLI's
token (CONTRIBUTING.md, Setting up).

```sh
gh auth refresh -s read:packages
NODE_AUTH_TOKEN=$(gh auth token) make setup   # once: toolchain check, dependencies, commit hook
make dev         # the web app on its mocks, no backend
make check       # lint and unit tests of what you changed, while you work
make lint test   # every static check and unit test, no Docker; before a commit
make dev-up      # the full stack: Caddy, api, PostgreSQL, Redis, all over mutual TLS
make dev-smoke   # {"status":"ok","version":"dev"}
make dev-invite EMAIL=you@example.org   # a one-time link to sign up as the first admin
make demo-up     # or: a seeded demo with one-click visits (deploy/OPERATIONS.md, Demo mode)
```

Step by step: [docs/tutorials/run-locally.md](docs/tutorials/run-locally.md).
To run it on your own server from a signed release:
[docs/tutorials/install-on-a-server.md](docs/tutorials/install-on-a-server.md).

## Start here

- [docs/README.md](docs/README.md): all documentation, also the
  documentation website that every instance serves at `/docs/` (`make
  docs`, then `make docs-preview`); the version on `main` is at
  https://data-insights-ai.github.io/aiyori/docs/, under the project's
  homepage https://data-insights-ai.github.io/aiyori/ (`homepage/`)
- [AGENTS.md](AGENTS.md): the rules for people and AI agents working on the
  code; [CONTRIBUTING.md](CONTRIBUTING.md): how to submit a change
- [tasks/](tasks/README.md): open work

## License

Aiyori is source-available under the PolyForm Internal Use License: an
organization may use, modify and self-host it for itself; running it for
others needs a commercial license. Accounts for customers, partners or
guests in a workspace your organization runs for its own business count
as your own use. Operating, hosting, installing or reselling Aiyori for
another organization needs a commercial license from datAInsights GmbH.
The terms are in [LICENSE](LICENSE), third-party notices in
[NOTICE](NOTICE) and, with their license texts, in `THIRD_PARTY_LICENSES`,
which every instance serves at `/docs/THIRD_PARTY_LICENSES`. The web
app's UI components come from the package `@data-insights-ai/ui`, which
has its own license (© datAInsights GmbH). A commercial license:
sales@data-insights.ai.
Security issues: [SECURITY.md](SECURITY.md).
