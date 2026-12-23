# Connectors

The decision is part of [ADR 0040](../adr/0040-agents.md); this page holds how it works and why.

Assistants reach outside data through connectors: MCP servers, A2A
agents ([Agent tools and sandbox](../explanation/agent-tools.md)) and Google. People expect to connect their own tools,
often several accounts at one provider, once and use them in any chat.
Aiyori is self-hosted: each installation registers its own Google OAuth
app, Internal in its Workspace.

## Person first

A person connects their tools under **Settings → Connectors**. A run
uses the connections of the person who asked, in direct conversations
and channels alike, never another person's. What a personal connection
read in a conversation others read is held for the asker (chat's
`HoldAnswer`), who posts it as seen or keeps it private; direct
messages and draft revisions are not held. The answer names every file,
mail and calendar range a tool read.

## One connector model

A catalog entry has a kind: `mcp` ([Agent tools and sandbox](../explanation/agent-tools.md)), `a2a`, or `builtin`, a
provider compiled into Aiyori (Google) with the interface of an MCP
server. A module offers a provider through `Provides.AssistantTools`
(ADR 0018); built-in calls run in the api on its internal port, remote
ones in the work role. Each tool has one spec (name, description, input
schema, read or write, access, key scope) for assistant runs and
Aiyori's MCP server.

The module `connectors` holds the catalog, the bindings and every
connection in its own schema; google and meetings get tools, calls and
fresh tokens from it through a narrow port and keep no tokens.

## Accounts and apps

A connection is a person's (or a channel's, shared) account at a
connector: account address, OAuth app, accesses. A person may hold
several per connector, labelled by the address the provider confirms;
then every tool takes `account` and each result names the account.

The OAuth app is the installation's (default, Internal, its own
Workspace only) or the person's own: an Internal app in their own
Workspace, or for a private Gmail an External app in production status
(unverified: a consent warning and 100 users; in Testing status refresh
tokens lapse after 7 days). Its client secret is sealed and never shown
again. The admin decides whether people may bring own apps and own MCP
URLs. Setup: [Your own Google app](../how-to/use/own-google-app.md).

## Accesses

The admin offers a subset of a connector's accesses; the person picks
at consent and adds more later. Google's Drive writes use `drive`,
since `drive.file` reaches only files opened in Google's picker. A run
gets only tools whose access its connection holds; writes only through
the person's own connection. A workflow's `connector` step writes
through the connections its owner may use, a channel's shared ones
included, as a standing yes its owner confirmed (ADR 0037). A writing tool asks to confirm (hook
action `confirm`) unless a trust rule lifts it ([Trust rules](../explanation/trust-rules.md)); a built-in
read goes only to the person's own account and needs none.

## No domain-wide delegation

Nothing in Aiyori reads a Workspace account no person connected. A
colleague's free/busy is asked with the asker's own Calendar token
(`freeBusy`).

## Meet transcripts

A call started with `/meet` in a channel is followed by a Workspace
Events subscription made with the starter's token. Google pushes the
transcript event by Pub/Sub to `/api/v1/meeting-events/google`, and the
transcript arrives as a thread in that channel. Only the first
conference in the call's space counts: a link used again is another
meeting, whose people need not know the channel. It needs the admin's
Pub/Sub topic and push service account.

## Tools on demand

The system prompt carries a compact index (per connector the asker's
accounts, the number of tools, and what is missing or failing and why);
`find_tools`, and where the provider has no tool search `load_tools`
and `call_tool`, load the rest. A loaded tool's call is a direct call to
rules, audit, confirmations and limits; a tool never found is refused.
No count of tools caps a run. Details:
[How assistants are built](assistants.md).

A failing source drops only its own tools; the failure is kept on the
connection, shown in the index and settings, and audited once per
reason.

## Settings

| Where | Holds |
|---|---|
| Administration → AI | catalog, shared connections, rules, organization instructions and assistants, budgets |
| Settings → Connectors | my connections, accounts and own apps |
| Settings → AI | my assistants and skills |
| an assistant's "what it can do" | effective instructions, skills, connectors and rules, each with why it is active or not |
| a channel's AI tab | mode, observer, event rules, skills, connectors, rules |

An assistant uses whatever the asker connected, optionally limited to
some connectors. "What it can do" is an API operation (ADR 0009). The
installation's Google app is set under Administration → Google
Workspace (`setConnectorInstallationApp`) and kept by the connectors
module; meetings keeps only Meet's Pub/Sub settings.

## Security

- A remote server's tokens are sealed with the AI keys' public key and
  opened only by the work role, a built-in connector's under
  `SECRETS_KEK` ([How assistants are built](../explanation/assistants.md#who-pays)), bound to connection, owner, connector and
  account; own apps' secrets under `SECRETS_KEK`, bound to
  person and app. Both are write-only and never in logs, audit or
  export.
- The api checks every built-in call against the run's asker and
  channel (`assistant.run_tool_grants`).
- A built-in tool needs its spec's scope; a remote one `connector:read`
  or `connector:write`. A channel-limited key uses its owner's
  connections only in those channels. Connecting, own apps and shared
  connections need a browser session (`x-api-key: false`).
- The audit records connection changes and every tool call by
  identifiers and the account's domain, never content.

## Consequences

- A leaked connection reads one account within its chosen accesses.
- Admins decide what may be connected, not tools per assistant.

## Alternatives weighed

- **Tool groups per assistant**: a second model beside connectors.
- **Domain-wide delegation**: one key that reads the whole domain.
- **A central verified Google app**: Aiyori has no central service.
- **A cap on a run's tools**: costs context and drops tools silently.
- **The place decides the tools** (calendar only in drafts, mail only in
  direct messages): assistants could not do in a channel what people
  ask there; the held answer keeps the protection.
- **Confirming each read in shared conversations**: interrupts several
  times per answer and asks about a query, not about what gets posted.
