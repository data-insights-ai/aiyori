# Glossary

Aiyori's own words and the package that owns each. Where the rest lives:
[folder structure](folder-structure.md).

| Term | Meaning | Where |
|---|---|---|
| admission | what a request is let in with: account, guest term, key or session | `internal/identity` (`Admission`) |
| agent | any account that is no person and can be asked: an assistant, an external agent or an integration's account; one participant model for all of them (ADR 0040) | `internal/modules/invocations` (`listAgents`) |
| assistant | an AI account that takes part in conversations; the organization's or a person's | `internal/modules/assistant` |
| autonomy | a channel's setting for what assistants and workflows change there: `act` puts it in effect at once, `propose` makes it a proposal; admins set the workspace's default and may hold every channel to `propose`, and a workflow has the setting too (ADR 0037, [Record, documents and polls](../explanation/documents-and-polls.md)) | `internal/chat` (`Channel.Autonomy`), `internal/identity` (`Autonomy`) |
| connector | a remote MCP server or A2A agent an admin lists ([Connectors](../explanation/connectors.md)) | `internal/modules/connectors` |
| contract (store) | the cases every store of a port passes, fake and PostgreSQL | `<core>test/contract`, `<module>test/contract*.go` |
| conversation | a channel or a direct conversation; chat's unit of membership and messages | `internal/chat` |
| core | the domains every module builds on: `audit`, `chat`, `compliance`, `identity`, `notify`, `realtime` | `internal/<core>`, `internal/module` |
| demo visitor | a throwaway account of a demo instance, forgotten after the visit | `internal/identity/visitors` |
| direct conversation | a conversation without a name between 2 to 8 fixed people | `internal/chat` (`KindDirect`) |
| due item | a row a round takes when its time comes, by the database's clock | `scheduledmessages`, `reminders`, `assistant/internal/tasks` |
| emergency account | an admin who keeps passkeys under "SSO only" ([Single sign-on](../explanation/sign-on.md)) | `internal/identity/emergency` |
| entry | one thing a channel's record keeps: a decision, a question or an action item, marked with who made it; `proposed` or `confirmed` | `internal/modules/memory` (`Entry`) |
| envelope | what Aiyori sends an external agent's webhook for an invocation (`InvocationEnvelope`), once the agent's owner opted in (ADR 0040) | `internal/modules/invocations` (`Envelope`) |
| event rule | before 0.5.0, a channel's rule that started an assistant without a mention; the upgrade copies each into a workflow | `internal/modules/assistant/internal/rules` |
| external agent | an agent that runs outside Aiyori: an account without a person, reached with API keys; the workspace's, or a person's own for their AI tool (ADR 0040) | `internal/identity/externalagents` |
| foreign input | a URL or mention in automation's change that only text no person of the channel wrote contains; the change waits as a proposal even where the channel acts ([Record, documents and polls](../explanation/documents-and-polls.md)) | `internal/modules/memory` (`foreign.go`) |
| fragment | a module's part of the API contract, `api/modules/<name>.yaml` (ADR 0003) | `api/modules` |
| grant | what an agent that is no member may read where it is asked: the channel's policy for it, the members' yes and the caps (ADR 0040) | `internal/modules/invocations/internal/grants` |
| group | a named set of people a message mentions ([User groups](../explanation/user-groups.md)) | `internal/modules/groups` |
| guest | an outside account that sees only the channels it was invited to ([Guests](../explanation/guests.md)) | `internal/identity/guests` |
| head | how one of a person's conversations stands, read by the sidebar (ADR 0032) | `internal/chat` (`Head`) |
| head topic | the realtime topic `head:<id>` of a large conversation | `internal/chat` (`HeadTopic`) |
| Hears | the outbox events a module reacts to | `internal/module` (`Provides.Hears`) |
| held answer | an answer that read a person's own data; theirs to post or keep | `internal/chat/answers` (`HeldFor`) |
| hook | a rule every tool call of an assistant passes: run, refuse or ask ([Agent tools and sandbox](../explanation/agent-tools.md)) | `assistant/internal/hooks` |
| in effect | an entry that counts and assistants read: a person's, a confirmed one, or automation's in a channel that acts and not from foreign input ([Record, documents and polls](../explanation/documents-and-polls.md)) | `internal/modules/memory` (`Entry.InEffect`) |
| invocation | one call of an agent, member or not, logged with its asker, grant, runtime and reply (ADR 0040) | `internal/modules/invocations` |
| kernel | a core's shared operations its parts build on | `Kernel` in `chat`, `identity`, `notify` |
| label | the workspace's word for a kind of channel ("customer"); the workspace's workflows that name it run in every channel with it (ADR 0037) | `internal/chat/labels` |
| legal hold | keeps the custodians' messages and files from deletion ([Legal holds and eDiscovery](../explanation/legal-holds.md)) | `internal/modules/holds` |
| lock order | the order transactions take locks in | `internal/identity/README.md`, ADR 0032 |
| manifest | a web feature's routes, entries, events and mocks | `web/src/features/<name>/manifest.ts` |
| module | a feature beside the cores with its own schema, fragment and web feature (ADR 0018) | `internal/modules/<name>` |
| observer | the assistant that reads a channel in observe mode | `internal/chat/observing` |
| outbox | the table a change writes its events into, in its own transaction | `internal/outbox` |
| part | a sub-package of a core for one domain | `internal/<core>/<part>` |
| payer | the key that pays a model call ([How assistants are built](../explanation/assistants.md#who-pays)) | `assistant/internal/billing` (`ResolvePayer`) |
| poll | a message with a question people vote on, closed by its sender, an owner or at its time ([Record, documents and polls](../explanation/documents-and-polls.md)) | `internal/chat/polls` |
| port | an interface a package defines for what it needs | the using package (`ports.go`) |
| position (seq) | a conversation's counter every change moves (ADR 0032) | `internal/chat/changes` |
| proposal | a change by automation in a channel set to `propose`, or from foreign input: shown, not in effect, until a person accepts it, which confirms it, or rejects it ([Record, documents and polls](../explanation/documents-and-polls.md)) | `internal/modules/memory` (`StateProposed`) |
| provisioning | accounts created and deactivated over SCIM ([Provisioning over SCIM](../explanation/provisioning.md)) | `internal/modules/scim` |
| read handle | the token an external agent reads its invocation's conversation with, within the grant; 15 minutes, or until a workflow's step stops waiting, never past the reply's close (ADR 0040) | `internal/modules/invocations/internal/handles` |
| realtime topic | the name an event is published under (`channel:<id>`, `user:<id>`) | `internal/realtime` |
| record | a channel's entries: what it decided, what is open and who does what ([Record, documents and polls](../explanation/documents-and-polls.md)) | `internal/modules/memory/internal/record` |
| relay | the api's loop that sends outbox entries on | `internal/app/outbox.go` |
| role (process) | `api` serves requests and realtime; `work` runs the jobs | `internal/app` |
| round | one pass of a background loop at a fixed interval | `internal/module` (`Round`, `Every`) |
| run | one answer of an assistant: model calls, tools, confirmations, payer | `assistant/internal/runs` |
| runtime | where an agent's work runs, derived from its account: `hosted` (an assistant), `external` (askable with a webhook and its owner's opt-in) or `none` (ADR 0040) | `internal/modules/invocations/internal/runtime` |
| service account | the older word for an external agent's account, in ADRs and migrations written before ADR 0040 | `internal/identity/externalagents` |
| shared channel | a channel relayed to another Aiyori instance ([Shared channels and link previews](../explanation/shared-channels.md)) | `internal/modules/shares` |
| side | whose bill a run is on: the channel's or the person's | `assistant/internal/billing` (`Policy`) |
| skill | a folder in the Agent Skills format that teaches an assistant a task | `assistant/internal/skills` |
| slot | a place a module fills and the core asks (ADR 0018) | `internal/module` (`Provides`), `web/src/features/slots/` |
| step | one action of a workflow, of a kind in the catalog; a step may wait, branch or hold steps of its own (ADR 0037) | `internal/modules/workflows/internal/definition` |
| SSO only | only emergency accounts and guests keep passkeys | `internal/identity/emergency` |
| trigger | what starts a workflow's run, of a kind in the catalog, such as a schedule or a message (ADR 0037) | `internal/modules/workflows/internal/definition` |
| trust rule | lets a tool call run without asking ([Trust rules](../explanation/trust-rules.md)) | `assistant/internal/trust` |
| wire | a module's composition root; only `internal/app` imports it | `internal/modules/<name>/wire` |
| workflow | one trigger and a list of steps that act for their owner, within the owner's rights, with versions and runs (ADR 0037) | `internal/modules/workflows` |
| workspace | one instance's organization: name, rules, limits, logo | `internal/identity/settings` |
