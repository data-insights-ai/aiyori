# Glossary

Aiyori's own words and the package that owns each. Where the rest lives:
[folder structure](folder-structure.md).

| Term | Meaning | Where |
|---|---|---|
| admission | what a request is let in with: account, guest term, key or session | `internal/identity` (`Admission`) |
| assistant | an AI account that takes part in conversations; the organization's or a person's | `internal/modules/assistant` |
| connector | a remote MCP server or A2A agent an admin lists (ADR 0029) | `internal/modules/connectors` |
| contract (store) | the cases every store of a port passes, fake and PostgreSQL | `<core>test/contract`, `<module>test/contract*.go` |
| conversation | a channel or a direct conversation; chat's unit of membership and messages | `internal/chat` |
| core | the domains every module builds on: `audit`, `chat`, `compliance`, `identity`, `notify`, `realtime` | `internal/<core>`, `internal/module` |
| demo visitor | a throwaway account of a demo instance, forgotten after the visit | `internal/identity/visitors` |
| direct conversation | a conversation without a name between 2 to 8 fixed people | `internal/chat` (`KindDirect`) |
| due item | a row a round takes when its time comes, by the database's clock | `scheduledmessages`, `reminders`, `assistant/internal/tasks` |
| emergency account | an admin who keeps passkeys under "SSO only" (ADR 0015) | `internal/identity/emergency` |
| event rule | a channel's rule that starts an assistant without a mention | `internal/modules/assistant/internal/rules` |
| fragment | a module's part of the API contract, `api/modules/<name>.yaml` (ADR 0003) | `api/modules` |
| group | a named set of people a message mentions (ADR 0014) | `internal/modules/groups` |
| guest | an outside account that sees only the channels it was invited to (ADR 0019) | `internal/identity/guests` |
| head | how one of a person's conversations stands, read by the sidebar (ADR 0032) | `internal/chat` (`Head`) |
| head topic | the realtime topic `head:<id>` of a large conversation | `internal/chat` (`HeadTopic`) |
| Hears | the outbox events a module reacts to | `internal/module` (`Provides.Hears`) |
| held answer | an answer that read a person's own data; theirs to post or keep | `internal/chat/answers` (`HeldFor`) |
| hook | a rule every tool call of an assistant passes: run, refuse or ask (ADR 0010) | `assistant/internal/hooks` |
| kernel | a core's shared operations its parts build on | `Kernel` in `chat`, `identity`, `notify` |
| legal hold | keeps the custodians' messages and files from deletion (ADR 0023) | `internal/modules/holds` |
| lock order | the order transactions take locks in | `internal/identity/README.md`, ADR 0032 |
| manifest | a web feature's routes, entries, events and mocks | `web/src/features/<name>/manifest.ts` |
| module | a feature beside the cores with its own schema, fragment and web feature (ADR 0018) | `internal/modules/<name>` |
| observer | the assistant that reads a channel in observe mode | `internal/chat/observing` |
| outbox | the table a change writes its events into, in its own transaction | `internal/outbox` |
| part | a sub-package of a core for one domain | `internal/<core>/<part>` |
| payer | the key that pays a model call (ADR 0005) | `assistant/internal/billing` (`ResolvePayer`) |
| port | an interface a package defines for what it needs | the using package (`ports.go`) |
| position (seq) | a conversation's counter every change moves (ADR 0032) | `internal/chat/changes` |
| provisioning | accounts created and deactivated over SCIM (ADR 0020) | `internal/modules/scim` |
| realtime topic | the name an event is published under (`channel:<id>`, `user:<id>`) | `internal/realtime` |
| relay | the api's loop that sends outbox entries on | `internal/app/outbox.go` |
| role (process) | `api` serves requests and realtime; `work` runs the jobs | `internal/app` |
| round | one pass of a background loop at a fixed interval | `internal/module` (`Round`, `Every`) |
| run | one answer of an assistant: model calls, tools, confirmations, payer | `assistant/internal/runs` |
| service account | an account without a person, reached with API keys; the workspace's, or a person's own for their AI tool | `internal/identity/serviceaccounts` |
| shared channel | a channel relayed to another Aiyori instance (ADR 0017) | `internal/modules/shares` |
| side | whose bill a run is on: the channel's or the person's | `assistant/internal/billing` (`Policy`) |
| skill | a folder in the Agent Skills format that teaches an assistant a task | `assistant/internal/skills` |
| slot | a place a module fills and the core asks (ADR 0018) | `internal/module` (`Provides`), `web/src/features/slots/` |
| SSO only | only emergency accounts and guests keep passkeys | `internal/identity/emergency` |
| trust rule | lets a tool call run without asking (ADR 0031) | `assistant/internal/trust` |
| wire | a module's composition root; only `internal/app` imports it | `internal/modules/<name>/wire` |
| workspace | one instance's organization: name, rules, limits, logo | `internal/identity/settings` |
