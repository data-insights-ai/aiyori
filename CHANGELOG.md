# Changelog

What each release of Aiyori added, changed and fixed, newest first. The
layout follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
the versions [Semantic Versioning](https://semver.org/). A release's
section is written from its commits, which are Conventional Commits
(`CONTRIBUTING.md`), with `make changelog VERSION=vX.Y.Z`, then edited
into notes a person reads. "Unreleased" holds notes written by hand for
the next release; at the release they open its section, and for the
first release they are the whole section.

## [Unreleased]

### Upgrade

- The upgrade from 0.4.9 stops the api and the work role before the
  migrations (`STOP=v0.5.0`), with the backup and `BACKUP_IDENTITY` such
  an upgrade needs: a 0.4.9 replica beside the new one would fire a
  webhook, event rule or recurring task its workflow fires as well, and
  change what the upgrade copied.

### Breaking

- **An agent is one thing in the API** (ADR 0040). `/agents` is the one
  collection of agents, hosted in Aiyori or running outside; the
  assistant and service-account paths are gone. A client calls instead:

  | Before | Now |
  |---|---|
  | `GET /assistants` | `GET /agents` (`listAgents`), a hosted agent's settings in `hosted` |
  | `POST /assistants` | `POST /agents` with `runtime: hosted` and the settings in `hosted` (`createAgent`) |
  | `POST /service-accounts` | `POST /agents` with `runtime: external`, `owner` `me` or `organization`, `role` |
  | `GET`, `PATCH /assistants/{assistantId}` | `GET`, `PATCH /agents/{agentId}` (`getAgent`, `updateAgent`; settings in `hosted`) |
  | `POST /assistants/{assistantId}/disable`, `/enable`, `POST /me/service-accounts/{userId}/disable` | `POST /agents/{agentId}/disable`, `/enable` |
  | `GET /assistants/{assistantId}/capabilities` | `GET /agents/{agentId}/capabilities` (`getAgentCapabilities`, a hosted agent's in `hosted`) |
  | `GET /me/service-accounts` | `GET /agents`, filtered by `ownerId` |
  | `/assistants/{assistantId}/versions`, `/evaluation-sets`, `/evaluations`, `/notes` | the same under `/agents/{agentId}/` (`listAgentVersions`, `listAgentNotes`, `createAgentNote`) |
  | `/service-accounts/{userId}/api-keys`, `endOwnerAccess` | `/agents/{agentId}/api-keys` (`listAgentApiKeys`, `createAgentApiKey`, `revokeAgentApiKey`, `endAgentOwnerAccess`) |
  | `/service-accounts/{userId}/webhook`, its secret and deliveries | `/agents/{agentId}/webhook` (`getAgentWebhook`, `setAgentWebhook`, `deleteAgentWebhook`, `rotateAgentWebhookSecret`, `listAgentWebhookDeliveries`) |
  | `/assistant-notes/{noteId}` (`updateAssistantNote`, `deleteAssistantNote`) | `/agent-notes/{noteId}` (`updateAgentNote`, `deleteAgentNote`) |
  | `listEvaluationSets`, `createEvaluationSet`, `updateEvaluationSet`, `deleteEvaluationSet`, `listEvaluations`, `startEvaluation`, `getEvaluation`, `deleteEvaluation` | the same paths as `listAgentEvaluationSets`, `createAgentEvaluationSet`, `updateAgentEvaluationSet`, `deleteAgentEvaluationSet`, `listAgentEvaluations`, `startAgentEvaluation`, `getAgentEvaluation`, `deleteAgentEvaluation` (and their MCP tools) |
  | A2A `/a2a/assistants/{assistantId}` and its `agent-card.json`, AG-UI `/ag-ui/assistants/{assistantId}` | `/a2a/agents/{agentId}`, `/a2a/agents/{agentId}/agent-card.json`, `/ag-ui/agents/{agentId}`; the card's `url` follows |
  | the export's `serviceAccounts` | `agents` |
  | `approveOAuthRequest`'s `newServiceAccount` and `serviceAccountId`; `serviceAccountId` of an OAuth grant and of an owner access request | `newAgent`, `agentId` |
  | `assistantId` in every request, answer, query and export (asking, answers, tasks, event rules, hooks, tool calls, ratings, evaluations, versions, notes, commands, translations, draft revisions, skill proposals, meeting feeds, templates) | `agentId` |
  | `updateChannel`'s `assistant`; a channel's `assistantMode` | `agent`; `agentMode` |
  | the workspace setting `serviceAccountCreation` | `externalAgentCreation` |
  | the notification setting `assistantReactions` | `agentReactions` |
  | the retention policy's `assistantRunDays` | `agentRunDays` |
  | the export's `serviceAccountWebhooks`, `assistantRuns`, `assistantVersions`, `assistantNotes` | `agentWebhooks`, `agentRuns`, `agentVersions`, `agentNotes` |
  | `/assistant-models`, `/assistant-instructions`, `/assistant-trust-policy`, `/assistant-hooks`, `/assistant-event-rules`, `/assistant-answers`, `/assistant-tasks`, `/assistant-templates`, `/assistant-template-validations`, `/assistant-template-previews`, `/applied-assistant-templates` | the same paths starting `/agent-` and `/applied-agent-templates`; `{assistantTaskId}` is `{agentTaskId}` |
  | every operation and MCP tool named `…Assistant…` (`askAssistant`, `listAssistantTasks`, `applyAssistantTemplate` and the others on those paths) | the same name with `Agent` (`askAgent`, `listAgentTasks`, `applyAgentTemplate`) |
  | a template part of kind `assistant`; a template application's and a preview part's `assistant`; `removeAppliedAssistantTemplate`'s `keepAssistant`; the template problems `assistantPart` and `templateAssistant` | kind `agent`; `agent`; `keepAgent`; `agentPart` and `templateAgent` |
  | a command's `source` `assistant` | `agent` |
  | the problem `noAssistant` of a translation, a draft revision or an answer | `noAgent` |
  | the schemas `Assistant`, `AssistantChange`, `AssistantCapabilities` and every other `…Assistant…` schema (`AssistantNote`, `AssistantTemplate`, `NotAskedAssistant` …) | `HostedAgent`, `HostedAgentChange`, `HostedAgentCapabilities` and the same name with `Agent` (`AgentNote`, `AgentTemplate`, `NotAskedAgent` …); a generated client's types follow |
  | the A2A card's name and texts "An assistant" | "An agent" |
  | a channel entry's `by.kind` `assistant` | `agent` |

  What only one runtime has answers the problem `wrongRuntime` (409)
  for an agent of the other runtime to whoever manages it. A user's,
  a directory entry's and a message author's `kind` is `person`,
  `agent`, `workflow` or `system` instead of `person`, `assistant` or
  `service`, and `listUsers` filters by these; an agent's `runtime` is
  `hosted` or `external`, no longer `none`, and an external agent says
  with `askable` whether it is asked where it is no member. A workflow's
  or integration's account is `workflow`, a provisioning connection's or
  meeting feed's account `system`; neither is listed among agents. An
  operation on an agent needs only the scope of its runtime:
  `assistant:*` for a hosted agent, `identity:*` for an external one.
  MCP tools follow the operations' new names.
- AI keys are AI providers: `/ai-keys` is `/ai-providers`, its
  operations and MCP tools are `listAiProviders`, `createAiProvider`,
  `deleteAiProvider`, `replaceAiProviderSecret` and
  `setAiProviderLimits`, the path parameter is `aiProviderId`, and a
  person's export holds `aiProviders` in place of `aiKeys`. The web app
  says "AI providers and usage" under `/settings/ai/providers` and
  `/admin/ai/providers`.
- Rules, skills, skill proposals and connectors name their scope with
  one schema, `AgentScope` (`organization`, `channel`, `person`,
  `agent`), in place of `AssistantHookScope`, `SkillScope`,
  `ConnectorScope` and the scope of a capability's rule. A client sends
  and reads `agent` where it used `assistant`, for example
  `listSkills?scope=agent&ownerId=…`.

For clients of the REST API and of MCP's `call_api`: one collection,
`/proposals` (`listProposals`, `getProposal`, `acceptProposal`,
`rejectProposal`, scopes `proposals:read` and `proposals:write`), holds
what waits for a person, each with its `kind` (`message`, `skill`,
`toolCall`, `recordEntry`, `ask`), who proposed it, where and since
when. A client ignores a kind it does not know. These operations are
gone:

- `listMessageProposals` and `sendMessageProposal`: use
  `listProposals?kind=message` and `acceptProposal` with the edits
  `{"markdown": …}`.
- `listSkillProposals`, `getSkillProposal`, `acceptSkillProposal` and
  `rejectSkillProposal`: use `listProposals?kind=skill`, `getProposal`
  (its `details` hold the files compared), `acceptProposal` with the
  edits `{"skillDigest": …, "files": […]}`, and `rejectProposal`.
- `listAssistantConfirmations` and `decideAssistantConfirmation`: use
  `listProposals?kind=toolCall`, `acceptProposal` with the edits
  `{"callHash": …, "readChannel"?, "always"?, "answer"?}`, and
  `rejectProposal` in place of `confirm: false`.
- `confirmChannelEntry`: use `acceptProposal` with the edits of
  `ChannelEntryConfirmation`; it also confirms an entry automation put
  in effect.
- The events `message-proposals.changed`, `skill_proposal.updated` and
  `assistant.confirmation.updated` are one, `proposals.changed`, with
  `proposalId`, on your own topic; for a record entry it goes to the
  channel's topic, without an id.
- Keys keep working with no step: a key with a module's scope (such as
  `assistant:read` and `assistant:write`, as an agent uses over A2A or
  AG-UI) reaches that module's kinds on `/proposals`, and
  `proposals:read` and `proposals:write` cover every kind. Accepting
  with your own edits (a message's text, a skill's files, an entry's
  fields, an answer) and approving a call still need the module's write
  scope, and approving a call `assistant-confirmation:write` as well.

A refused edit answers 422 with `reason` and `where`, an `ask` (answered
on its message) 409.

- **Incoming and outgoing webhooks, slash commands, event rules and
  recurring tasks are workflows** (ADR 0037). The upgrade copies each
  into a workflow of the same id, owned and paused as before; nobody has
  to do anything. Webhook URLs, tokens, signing secrets and payloads
  stay the same: an incoming webhook still answers `201` with the
  message, and a registered slash command becomes a workspace workflow
  whose command works in every channel and direct conversation, calls
  its service with the same payload and answers as before. A caller
  notices this:
  - `cancelAgentTask` refuses a copied recurring task with `409`: it is
    deleted as its workflow.
  - A copy keeps its source's limits (no runs per hour, no pause after
    failed runs) until a version of it is written; then the workflow
    policy applies. A copied incoming webhook whose workflow was edited
    so it no longer posts the message first answers `409` on its old
    URL.
  - Disabling a copy, or writing a version of it, stops its webhook,
    rule or command for a rollback too; deleting it deletes them.
    Enabling it again unchanged brings it back as it was. A webhook,
    rule or task edited during the upgrade is copied again as it is
    now. A paused event rule is copied paused (`pausedReason`
    `sourcePaused`).
  - A channel's workflow may not take the name of a copied slash
    command, which works in every channel.
  - A recurring task an agent set without your yes, or one set with an
    API key, is copied paused (`pausedReason` `review`):
    as a workflow it would act on your full access. You are told, and
    it waits in Waiting for you (kind `workflowReview`) until you check
    and enable or delete it.
  - An integration's account keeps no API key: the keys an admin issued
    it are revoked.

- **The operations of webhooks, slash commands, event rules and
  recurring tasks are gone** (ADR 0037). Since the upgrade copies each
  into a workflow, a client manages them through the workflow
  operations. Webhook URLs, tokens, signatures and payloads, the
  composer's commands (`listCommands`, `runCommand`) and an outside
  agent's webhook stay. A client calls instead:

  | Before | Now |
  |---|---|
  | `GET`, `POST /channels/{channelId}/webhooks` (`listWebhooks`, `createWebhook`) | `GET`, `POST /workflows` (`listWorkflows`, `createWorkflow`) with the `channelId`, trigger `webhook` and a `post` step for an incoming webhook, trigger `message` and a `call` step for an outgoing one |
  | `PATCH /webhooks/{webhookId}` (`updateWebhook`) | `PATCH /workflows/{workflowId}` (`updateWorkflow`) |
  | `DELETE /webhooks/{webhookId}` (`deleteWebhook`) | `DELETE /workflows/{workflowId}` (`deleteWorkflow`) |
  | `POST /webhooks/{webhookId}/secret` (`rotateWebhookSecret`) | `POST /workflows/{workflowId}/webhook-token` (`rotateWorkflowWebhookToken`) for an incoming webhook's URL, `POST /workflows/{workflowId}/signing-secret` (`rotateWorkflowSigningSecret`) for a signing secret |
  | `POST /webhooks/{webhookId}/resume` (`resumeWebhook`) | `POST /workflows/{workflowId}/resume` (`resumeWorkflow`) |
  | `GET /webhooks/{webhookId}/deliveries`, `GET /slash-commands/{commandId}/deliveries` (`listWebhookDeliveries`, `listSlashCommandDeliveries`) | `GET /workflows/{workflowId}/runs` (`listWorkflowRuns`) |
  | `GET`, `POST /slash-commands` (`listSlashCommands`, `createSlashCommand`) | `GET`, `POST /workflows` (`listWorkflows`, `createWorkflow`) with scope `workspace`, trigger `command` and a `call` step |
  | `PATCH`, `DELETE /slash-commands/{commandId}` (`updateSlashCommand`, `deleteSlashCommand`) | `PATCH`, `DELETE /workflows/{workflowId}` (`updateWorkflow`, `deleteWorkflow`) |
  | `POST /slash-commands/{commandId}/secret` (`rotateSlashCommandSecret`) | `POST /workflows/{workflowId}/signing-secret` (`rotateWorkflowSigningSecret`) |
  | `GET`, `POST /agent-event-rules` (`listAgentEventRules`, `createAgentEventRule`) | `GET`, `POST /workflows` (`listWorkflows`, `createWorkflow`) with the `channelId`, trigger `message`, `member` or `recordChanged` and an `agent` or `remind` step |
  | `PATCH`, `DELETE /agent-event-rules/{eventRuleId}` (`updateAgentEventRule`, `deleteAgentEventRule`) | `PATCH`, `DELETE /workflows/{workflowId}` (`updateWorkflow`, `deleteWorkflow`) |
  | `POST /agent-tasks` (`createAgentTask`) | `POST /workflows` (`createWorkflow`) with scope `person`, trigger `schedule` and an `agent` step |

  A copy has its source's id, so `/workflows/{workflowId}` takes the id
  a client kept. `listAgentTasks` no longer lists a recurring task once
  it is copied, and an answer's `eventRuleId` names the workflow of that
  id. The matching MCP tools are gone too.

  In the web app, a channel's **Details → Integrations** tab,
  **Administration → Slash commands** and the event rules on a
  channel's **Agents** tab are gone: their webhooks, commands and rules
  are listed under the channel's **Workflows** and the admins'
  **Administration → Workflows**. A channel's meeting feeds moved to its
  own **Meetings** tab. The morning summary a new assistant offers is a
  workflow of the person's own, and an assistant's `schedule_task`
  sets up such a workflow instead of a recurring task.

### Added

- **A channel's webhook workflow may post under a name of its own**: its
  trigger's `overrides` (**Allow a name and icon of its own**) lets the body's
  `username` and `icon_emoji` name the message, as an incoming webhook
  that allowed it did. An `agent` step of a person's own workflow may
  read a channel beside where it answers (`reads`), as the person may
  read it when it runs; a recurring task that read a channel is copied
  reading it.

- **Activity → Waiting for you** lists, oldest first and counted, what
  waits for your yes: messages your agents propose, skills assistants
  propose, tool calls and questions an answer waits for, entries
  proposed for a conversation's record, and a workflow's question to
  you, which links to its message. Each is decided in place; the other
  places say how many wait and link there. The page of skill proposals
  under **Settings → AI** is gone.
- Admins read what the hourly limits used in the last hour:
  `getAgentInvocationUse` names the askers and conversations with the
  most agent invocations against `AGENT_INVOCATIONS_PER_ASKER_PER_HOUR`
  and `AGENT_INVOCATIONS_PER_CHANNEL_PER_HOUR`, `getAiRunUse` the people
  with the most runs against `AI_RUNS_PER_PERSON_PER_HOUR`, and
  `getWorkflowRunUse` the workflows with the most runs, each in its
  channel, with their open runs.
- **Administration → Limits** shows every limit on what agents use, each
  beside what the busiest used of it: agent invocations per person and
  conversation, runs per person, money per person on the AI providers,
  and workflow runs. The caps left **Administration → Agents** and the
  personal spending limits left **AI providers and usage** for it.
- One **Rules for agents** page per scope holds its instructions, rules,
  skills and connectors and says what comes before it: **Administration
  → AI → Rules for agents** for the workspace, **Settings → AI → Rules
  for agents** for oneself, a channel's **Details → Agents**, and an
  agent's dialog. It replaces the pages Instructions, Skills and Rules;
  their old addresses lead to it.

### Changed

- The web app shows every agent as an **Agent**: **New agent** first
  asks whether it runs in Aiyori or outside, and an agent that runs
  outside is marked **Agent · outside** with the host it sends to.

- A chain of agents stops at 3 hops, for members and every other agent
  alike: a person's message is 0 hops deep, and an agent it asks runs
  one deeper. A message that declares `agentHops: 3`, such as an
  integration relaying an agent's request, still posts, but an agent it
  mentions is no longer asked: its answer closes at once with the
  problem `agentUnreachable`.
- A mention of an assistant in a direct conversation it is no member of
  now counts against the asker's cap of 30 agent invocations per hour
  (`AGENT_INVOCATIONS_PER_ASKER_PER_HOUR`), as every invocation of an
  agent that is no member does; past it the reply closes as
  `rateLimited`.
- Entries and edits by assistants, workflows and closed polls count at
  once in every channel whose owners chose no autonomy, unless they come
  from foreign input (links or mentions no person sent): existing
  workspaces start with the default **act**. Under 0.4 such automation
  only proposed. **Administration → Workspace → Autonomy** sets the
  default back to **propose**, or holds every channel to propose. Through
  the API, an entry in effect has `inEffect: true` even while its
  `state` is `proposed`; a client that took `state: confirmed` to mean
  "counts" reads `inEffect` instead.

## [0.4.9] - 2026-12-19

A hotfix of v0.4.8, which was tagged but never released: the release
scan stopped its images on busybox. v0.4.9 holds v0.4.8 (release
candidates on Compose hosts) and moves the images to Alpine 3.25. A host
on v0.4.7 deploys it directly; the deploy needs no step of its own and
no reindex.

### Fixed

- **images:** the postgres and web images run on Alpine 3.25. The
  postgres image is the official PostgreSQL 18.7 image on Alpine 3.25;
  the data directory keeps its owner, and the database sorts text as
  before. The web image is Alpine 3.25 with Caddy built by us, without
  curl and libcap. No Alpine release carries a fixed busybox yet:
  CVE-2026-124747, CVE-2026-38753 and CVE-2026-38755 are accepted in
  both images until 2027-01-16 (#104)
  ([6e75493](https://github.com/data-insights-ai/aiyori/commit/6e75493bd5c91eb4464a8556d625e9f09513b1b9))

## [0.4.8] - 2026-12-19

A hotfix of v0.4.7 for the deploy scripts only; Aiyori itself is
unchanged. A Compose host deploys with the `deploy.sh` of the release it
runs, so a host on v0.4.8 can then take release candidates such as
v0.5.0-rc.1, which v0.4.7's script refuses. The deploy needs no step of
its own.

### Added

- **deploy:** a Compose host deploys release candidates `vX.Y.Z-rc.N`
  (`deploy.sh release vX.Y.Z-rc.N`): they are verified like a release,
  order before their release (v0.4.8 < v0.5.0-rc.1 < v0.5.0-rc.2 <
  v0.5.0), are backed up and pruned like one, and the release replaces
  its candidate; rollback is as before. A tag is checked as a whole, so
  a value with a second line no longer passes (#103)
  ([ce68c93](https://github.com/data-insights-ai/aiyori/commit/ce68c93c5d10c59e463d5d67323be76e12bf280c))
- **release:** a hotfix of 0.4.x still finds its release once a release
  candidate of a later version is tagged (#103)

## [0.4.7] - 2026-12-16

A hotfix of v0.4.6, which was tagged but never released: the release
scan stopped its images, so they were never signed. v0.4.7 holds all of
v0.4.6 below.

### Upgrade

- A Compose host that runs v0.4.5 upgrades with `deploy.sh release
  v0.4.7` alone; read the v0.4.6 section below as part of this one.

### Security

- The PostgreSQL image carries krb5-libs 1.22.4 (CVE-2026-137717,
  CVE-2026-144713, CVE-2026-144714 and four lesser ones), and the web
  image's Caddy is built with golang.org/x/net v0.64.0 (GO-2026-7051) ([27d5c3c](https://github.com/data-insights-ai/aiyori/commit/27d5c3c42982d7a5865d304ddc8677263d1c0a9e)).

## [0.4.6] - 2026-12-16

A hotfix of v0.4.5. Never released: install v0.4.7.

### Upgrade

- With v0.4.7, a Compose host that runs v0.4.5 upgrades with
  `deploy.sh release v0.4.7` alone.
- The update itself still runs v0.4.5's release, which removes no old
  backup or image. The first release after v0.4.6 clears them; to free
  the space now, run `deploy/compose/deploy.sh prune <backup dir>` with
  the backup this update made.

### Security

- Assistant tasks and follow-ups that run unattended could write to a
  destination that only an ordinary trust rule allowed, without an
  "also unattended" rule for it (v0.4.3 to v0.4.5). Every write of an
  unattended run now needs a rule marked "also unattended" for each of
  its destinations ([8520325](https://github.com/data-insights-ai/aiyori/commit/8520325facbf80b757e1def9a1de7455a816e972)).
- Switching unattended rules off took effect only at a task's next
  start. A running task now rereads the policy before each write and
  refuses the write when the policy cannot be read ([cb02ce7](https://github.com/data-insights-ai/aiyori/commit/cb02ce728e3526f0d1807654fb152f8b2ac57695)).

### Fixed

- A push notification names who sent the message, instead of "Aiyori"
  twice. A sender whose name passes for Aiyori or a workspace is marked
  by kind; the push still carries no message text ([e044776](https://github.com/data-insights-ai/aiyori/commit/e0447764ee423f956c36c7d421412c6799e1725b)).
- A release keeps only its own pre-deploy backup and the images its
  rollback needs, instead of every earlier one; the regular backups are
  untouched ([8ce80b0](https://github.com/data-insights-ai/aiyori/commit/8ce80b015033b0ce3f4068a13ac26fafd481129d)).
- A rollback keeps every backup and the images they roll back to ([39e8a30](https://github.com/data-insights-ai/aiyori/commit/39e8a309e3aadd0f44d673184ad80466203abba2)).

## [0.4.5] - 2026-12-15

### Upgrade

- A Compose host that runs v0.4.4 upgrades with `deploy.sh release
  v0.4.5` alone.
- With `WAL_ARCHIVE_TO` set, the schedule now removes archived WAL
  segments there; it needs rsync 3.1 or later on both ends (not
  openrsync).

### Fixed

- Back-channel logout from a single sign-on provider: a logout signed
  with a key the provider just rotated, or arriving while the
  provider's keys could not be fetched, is answered 503 with
  `Retry-After` and heard on the provider's retry, instead of being
  refused for good while the person's sessions lived on. A provider
  whose key set fails or times out is logged with the cause, at most
  once a minute per provider (deploy/OPERATIONS.md, Single sign-on).
- With `WAL_ARCHIVE_TO` set, the WAL archive grew without end: the
  daily backup and the weekly base backup now remove what is older than
  `BACKUP_KEEP_DAYS` and not needed by the oldest base backup kept, so
  erased personal data leaves it within that time. Other files at the
  destination stay. A prune that keeps failing raises
  `WALArchivePruneFailing` (deploy/OPERATIONS.md, A smaller RPO).

## [0.4.4] - 2026-12-15

### Upgrade

- `deploy.sh release` installs the daily backup and the monthly audit
  schedule: as root on a host with systemd the timers `aiyori-backup`
  and `aiyori-audit` (`systemctl list-timers 'aiyori-*'`), otherwise a
  marked block in the crontab of the operator who runs Compose
  (`crontab -l`). `BACKUP_TIME` sets the time (default 03:15);
  `deploy.sh schedule` applies a change.
- A crontab line added by hand per the old instructions is replaced, not
  doubled, when it has the documented shape and runs this host's
  `deploy/`: what it named moves into `deploy/compose/.env`
  (`BACKUP_COPY_TO`, `BACKUP_KEEP_DAYS`, `WAL_ARCHIVE_TO`, and a
  `BACKUP_UNENCRYPTED=yes` or `BACKUP_RECIPIENTS` set on the line). A
  line that backs up this host in another form (another rsync, an
  `ssh` option) stays, the schedule leaves the daily backup to it, and
  `deploy.sh` names it: remove it and run `deploy.sh schedule`, with
  its destination in `BACKUP_COPY_TO`, to have the schedule take over.
- On a host with systemd timers the copy to `BACKUP_COPY_TO` runs as
  root, where the hand-made line ran as the operator: root's SSH key and
  `known_hosts` must reach the destination (`sudo ssh <host>` once). A
  copy that fails fails the run and fires `BackupCopyFailing` once
  `BACKUP_MAX_AGE_HOURS` passed without one.
- As root the schedule refuses a `deploy/` or `BACKUP_ROOT` that another
  user may write, or a directory above them that others may write, and
  names the entries to check against the release. The root:root 0664
  and 0775 files that bundles up to 0.4.3 unpacked pass, and
  `deploy.sh release` takes their group's write bit when it unpacks
  (deploy/OPERATIONS.md, Backup and restore).
- `BackupTooOld` also fires on a host that has recorded no backup by
  `BACKUP_MAX_AGE_HOURS` after the schedule was installed.

### Fixed

- A Compose host had no daily backup unless the operator added a
  crontab line by hand; now `deploy.sh` schedules it and the monthly
  audit check. A daily backup and a deploy no longer run into each
  other: both wait for the other's lock.
- Release bundles are packed and unpacked without group write, so a
  root schedule runs only files root alone can change.
- A release no longer rolls back when `deploy/` holds a directory the
  operator cannot read; `deploy.sh` names it instead.

## [0.4.3] - 2026-12-15

### Upgrade

- A Compose host that runs v0.4.2 upgrades with `deploy.sh release
  v0.4.3` alone; the new migrations build their indexes concurrently
  and need no stop of v0.4.2.
- The alert `BackupTooOld` counts from the first backup this release's
  `backup.sh` takes, usually the next daily cron run; a host that backs
  up less often sets `BACKUP_MAX_AGE_HOURS` in `deploy/compose/.env`.
  `deploy.sh` creates `.state/metrics`, which `node-exporter` reads; if
  `secrets.sh` warns that it is not writable, chown it to the operator,
  or backups are not recorded and the alert fires. After a rollback to
  v0.4.2, whose `backup.sh` records nothing, the alert fires once the
  last recorded backup is too old (deploy/OPERATIONS.md, Backup too
  old).
- Mail: a connection to the mail server now gives up after
  `SMTP_DIAL_TIMEOUT` (default 5 s; on Kubernetes an optional key of the
  config map). Many hosters block ports 25 and 465: use 587 with
  `SMTP_TLS=starttls` or the provider's other port (deploy/OPERATIONS.md,
  Web push and the email digest).
- An installed app's large icons are made from the workspace's logo,
  which is now stored at up to 512 pixels a side: upload a logo again
  if it was smaller than that.

### Added

- Malware scanning of uploads: admins connect a scanner they run or buy
  that speaks ICAP, such as ClamAV behind c-icap (Administration →
  Malware scanning, or `updateScanningSettings`). A file being checked
  can be sent but not opened; one with malware is blocked, its uploader
  notified and the audit log told. Larger files and the behaviour while
  the scanner is down are the admin's choice. Files stored before
  scanning was on, while it was off or by an import are checked
  afterwards at a pace the admins set, and stay available until then;
  the admins see the progress live. A blocked file stays in a legal
  hold's export as marked evidence. The scanner's own size limits must
  cover the largest file Aiyori checks, or the scanner reports a larger
  file as clean unchecked (handbook, Scan attachments for malware).
  `getAttachment` reads a file's state; files show a new state
  `blocked`, which an older browser tab shows as unavailable until it
  reloads.
- Admins see the pending invitations under People, with whether each
  one's mail reached the mail server, and send a mail that was not
  delivered again (new link, the old one stops working). The API has
  `listInvites` and `resendInviteMail`; an invitation carries
  `mailState`.
- Webhooks can send a bearer token: a service account's webhook, a
  channel's webhooks and slash commands take an optional token that
  Aiyori sends as `Authorization: Bearer …` beside its signature, for
  tools such as Grok Bot routines that accept a webhook only so. It is
  stored encrypted, never shown again, and must be entered again when
  the URL changes; only an admin changes the token of a webhook an
  admin set up. How to connect a Grok Bot:
  docs/how-to/connect-a-grok-bot.md.
- The installed app shows the workspace's name and logo instead of
  "Aiyori": on Android and desktop browsers through the web app
  manifest, on an iPhone or iPad as its Home Screen icon and name. The
  icons are made from the logo on the server, for any use and maskable;
  without a logo the app keeps Aiyori's. Chrome, Edge and Android pick
  up a later change at a later start; iOS keeps what it was added with.
- Compose alerts: `BackupTooOld` mails when the last complete
  `backup.sh` backup is older than 26 hours (`BACKUP_MAX_AGE_HOURS` in
  `.env`); `MailFailing` when more than half of the mails of the last
  30 minutes failed, at least 3, for 10 minutes, not counting addresses
  the server refuses (deploy/OPERATIONS.md, Backup and restore, Mail
  failing).

### Changed

- Every mail Aiyori sends (invitations, recoveries, account notices, the
  digest, missed mentions, the digest's confirmation) comes in the
  workspace's look: plain text and HTML with the workspace's name and
  logo, the design system's colours, light and dark, one button for
  what to do and the link as text. No remote images, no tracking.
  Subjects and the sender's name are the workspace's; a name in
  `SMTP_FROM` still wins. Each mail is in the recipient's language.
- Inviting by mail no longer waits for the mail server: the link goes
  in the background, each invitation on its own schedule of up to 5
  attempts within at most about 15 minutes, so a blocked SMTP port no
  longer holds the page until the connection times out. An address the
  server refuses, or an invitation that expired before its mail went,
  is not tried again; the invitation shows the mail failed.
  `createInvites` answers `mailState: sending` instead of the problem
  `mailFailed`. The digest's confirmation link goes the same way.

### Fixed

- Releasing: the release gate runs the integration tests on the
  postgres image of the commit it gates, not on whatever image the local
  tag held, and reruns only the suites that failed. Local image builds
  carry no provenance attestation with build times, so a rebuild from
  the build cache keeps its image ID.
- Migrations: a concurrent index build stopped by a lock wait is
  rebuilt on the next migrate; the expand-only check accepts such a
  rebuild only for an index the same migration introduces, in the
  table's schema.

### API changes

- **Warning:** `GET /audit-events`: added the new `attachment.blocked` enum value to the `items/items/action` response property for the response status `200`
- **Warning:** `GET /audit-events`: added the new `attachment.released_unscanned` enum value to the `items/items/action` response property for the response status `200`
- **Warning:** `GET /audit-events`: added the new `invite.mail_resent` enum value to the `items/items/action` response property for the response status `200`
- **Warning:** `GET /audit-events`: added the new `scanning_settings.updated` enum value to the `items/items/action` response property for the response status `200`
- **Warning:** `GET /audit-events/export`: added the new `attachment.blocked` enum value to the `items/action` response property for the response status `200`
- **Warning:** `GET /audit-events/export`: added the new `attachment.released_unscanned` enum value to the `items/action` response property for the response status `200`
- **Warning:** `GET /audit-events/export`: added the new `invite.mail_resent` enum value to the `items/action` response property for the response status `200`
- **Warning:** `GET /audit-events/export`: added the new `scanning_settings.updated` enum value to the `items/action` response property for the response status `200`
- **Warning:** `POST /channels/{channelId}/attachments`: added the new `blocked` enum value to the `state` response property for the response status `201`
- **Warning:** `GET /channels/{channelId}/files`: added the new `blocked` enum value to the `items/items/attachment/state` response property for the response status `200`
- **Warning:** `GET /channels/{channelId}/messages`: added the new `blocked` enum value to the `items/items/attachments/items/state` response property for the response status `200`
- **Warning:** `POST /channels/{channelId}/messages`: added the new `blocked` enum value to the `attachments/items/state` response property for the response status `201`
- **Warning:** `GET /channels/{channelId}/pins`: added the new `blocked` enum value to the `items/items/message/attachments/items/state` response property for the response status `200`
- **Warning:** `GET /me/export`: added the new `attachment.blocked` enum value to the `auditEvents/items/action` response property for the response status `200`
- **Warning:** `GET /me/export`: added the new `attachment.released_unscanned` enum value to the `auditEvents/items/action` response property for the response status `200`
- **Warning:** `GET /me/export`: added the new `invite.mail_resent` enum value to the `auditEvents/items/action` response property for the response status `200`
- **Warning:** `GET /me/export`: added the new `scanning_settings.updated` enum value to the `auditEvents/items/action` response property for the response status `200`
- **Warning:** `POST /message-proposals/{messageProposalId}/send`: added the new `blocked` enum value to the `attachments/items/state` response property for the response status `201`
- **Warning:** `GET /messages`: added the new `blocked` enum value to the `items/items/attachments/items/state` response property for the response status `200`
- **Warning:** `GET /messages/{messageId}`: added the new `blocked` enum value to the `attachments/items/state` response property for the response status `200`
- **Warning:** `PATCH /messages/{messageId}`: added the new `blocked` enum value to the `attachments/items/state` response property for the response status `200`
- **Warning:** `POST /messages/{messageId}/answers`: added the new `blocked` enum value to the `attachments/items/state` response property for the response status `201`
- **Warning:** `PATCH /messages/{messageId}/interaction`: added the new `blocked` enum value to the `attachments/items/state` response property for the response status `200`
- **Warning:** `POST /messages/{messageId}/interaction/answers`: added the new `blocked` enum value to the `attachments/items/state` response property for the response status `200`
- **Warning:** `POST /messages/{messageId}/quotes`: added the new `blocked` enum value to the `attachments/items/state` response property for the response status `201`
- **Warning:** `GET /messages/{messageId}/replies`: added the new `blocked` enum value to the `items/items/attachments/items/state` response property for the response status `200`
- **Warning:** `GET /saved-messages`: added the new `blocked` enum value to the `items/items/message/attachments/items/state` response property for the response status `200`
- **Warning:** `GET /search/messages`: added the new `blocked` enum value to the `items/items/message/attachments/items/state` response property for the response status `200`
- **Warning:** `GET /search/workspace`: added the new `blocked` enum value to the `items/items/message/attachments/items/state` response property for the response status `200`
- **Warning:** `GET /threads`: added the new `blocked` enum value to the `items/items/root/attachments/items/state` response property for the response status `200`
- **Warning:** `POST /endpoints/integrations/hooks/{webhookId}`: added the new `blocked` enum value to the `attachments/items/state` response property for the response status `201`
- `GET /attachments/{attachmentId}`: endpoint added
- `GET /audit-events`: added the new enum value `attachment.blocked` to the `query` request parameter `action`
- `GET /audit-events`: added the new enum value `attachment.released_unscanned` to the `query` request parameter `action`
- `GET /audit-events`: added the new enum value `invite.mail_resent` to the `query` request parameter `action`
- `GET /audit-events`: added the new enum value `scanning_settings.updated` to the `query` request parameter `action`
- `GET /audit-events/export`: added the new enum value `attachment.blocked` to the `query` request parameter `action`
- `GET /audit-events/export`: added the new enum value `attachment.released_unscanned` to the `query` request parameter `action`
- `GET /audit-events/export`: added the new enum value `invite.mail_resent` to the `query` request parameter `action`
- `GET /audit-events/export`: added the new enum value `scanning_settings.updated` to the `query` request parameter `action`
- `POST /channels/{channelId}/attachments`: added the optional property `scan` to the response with the `201` status
- `POST /channels/{channelId}/attachments`: added the optional property `threat` to the response with the `201` status
- `GET /channels/{channelId}/files`: added the optional property `items/items/attachment/scan` to the response with the `200` status
- `GET /channels/{channelId}/files`: added the optional property `items/items/attachment/threat` to the response with the `200` status
- `GET /channels/{channelId}/messages`: added the optional property `items/items/attachments/items/scan` to the response with the `200` status
- `GET /channels/{channelId}/messages`: added the optional property `items/items/attachments/items/threat` to the response with the `200` status
- `POST /channels/{channelId}/messages`: added the optional property `attachments/items/scan` to the response with the `201` status
- `POST /channels/{channelId}/messages`: added the optional property `attachments/items/threat` to the response with the `201` status
- `GET /channels/{channelId}/pins`: added the optional property `items/items/message/attachments/items/scan` to the response with the `200` status
- `GET /channels/{channelId}/pins`: added the optional property `items/items/message/attachments/items/threat` to the response with the `200` status
- `GET /channels/{channelId}/webhooks`: added the required property `items/items/bearerTokenSet` to the response with the `200` status
- `POST /channels/{channelId}/webhooks`: added the new optional request property `bearerToken`
- `POST /channels/{channelId}/webhooks`: added the required property `webhook/bearerTokenSet` to the response with the `201` status
- `GET /invites`: endpoint added
- `POST /invites`: added the optional property `items/items/invite/mailState` to the response with the `200` status
- `POST /invites/{inviteId}/mail`: endpoint added
- `POST /message-proposals/{messageProposalId}/send`: added the optional property `attachments/items/scan` to the response with the `201` status
- `POST /message-proposals/{messageProposalId}/send`: added the optional property `attachments/items/threat` to the response with the `201` status
- `GET /messages`: added the optional property `items/items/attachments/items/scan` to the response with the `200` status
- `GET /messages`: added the optional property `items/items/attachments/items/threat` to the response with the `200` status
- `GET /messages/{messageId}`: added the optional property `attachments/items/scan` to the response with the `200` status
- `GET /messages/{messageId}`: added the optional property `attachments/items/threat` to the response with the `200` status
- `PATCH /messages/{messageId}`: added the optional property `attachments/items/scan` to the response with the `200` status
- `PATCH /messages/{messageId}`: added the optional property `attachments/items/threat` to the response with the `200` status
- `POST /messages/{messageId}/answers`: added the optional property `attachments/items/scan` to the response with the `201` status
- `POST /messages/{messageId}/answers`: added the optional property `attachments/items/threat` to the response with the `201` status
- `PATCH /messages/{messageId}/interaction`: added the optional property `attachments/items/scan` to the response with the `200` status
- `PATCH /messages/{messageId}/interaction`: added the optional property `attachments/items/threat` to the response with the `200` status
- `POST /messages/{messageId}/interaction/answers`: added the optional property `attachments/items/scan` to the response with the `200` status
- `POST /messages/{messageId}/interaction/answers`: added the optional property `attachments/items/threat` to the response with the `200` status
- `POST /messages/{messageId}/quotes`: added the optional property `attachments/items/scan` to the response with the `201` status
- `POST /messages/{messageId}/quotes`: added the optional property `attachments/items/threat` to the response with the `201` status
- `GET /messages/{messageId}/replies`: added the optional property `items/items/attachments/items/scan` to the response with the `200` status
- `GET /messages/{messageId}/replies`: added the optional property `items/items/attachments/items/threat` to the response with the `200` status
- `GET /saved-messages`: added the optional property `items/items/message/attachments/items/scan` to the response with the `200` status
- `GET /saved-messages`: added the optional property `items/items/message/attachments/items/threat` to the response with the `200` status
- `GET /scanning-settings`: endpoint added
- `PATCH /scanning-settings`: endpoint added
- `GET /search/messages`: added the optional property `items/items/message/attachments/items/scan` to the response with the `200` status
- `GET /search/messages`: added the optional property `items/items/message/attachments/items/threat` to the response with the `200` status
- `GET /search/workspace`: added the optional property `items/items/message/attachments/items/scan` to the response with the `200` status
- `GET /search/workspace`: added the optional property `items/items/message/attachments/items/threat` to the response with the `200` status
- `GET /service-accounts/{userId}/webhook`: added the required property `bearerTokenSet` to the response with the `200` status
- `PUT /service-accounts/{userId}/webhook`: added the new optional request property `bearerToken`
- `PUT /service-accounts/{userId}/webhook`: added the required property `allOf[#/components/schemas/AccountWebhook]/bearerTokenSet` to the response with the `201` status
- `PUT /service-accounts/{userId}/webhook`: added the required property `bearerTokenSet` to the response with the `200` status
- `POST /service-accounts/{userId}/webhook/secret`: added the required property `allOf[#/components/schemas/AccountWebhook]/bearerTokenSet` to the response with the `200` status
- `GET /slash-commands`: added the required property `items/items/bearerTokenSet` to the response with the `200` status
- `POST /slash-commands`: added the new optional request property `bearerToken`
- `POST /slash-commands`: added the required property `command/bearerTokenSet` to the response with the `201` status
- `PATCH /slash-commands/{commandId}`: added the new optional request property `bearerToken`
- `PATCH /slash-commands/{commandId}`: added the required property `bearerTokenSet` to the response with the `200` status
- `POST /slash-commands/{commandId}/secret`: added the required property `command/bearerTokenSet` to the response with the `200` status
- `GET /threads`: added the optional property `items/items/root/attachments/items/scan` to the response with the `200` status
- `GET /threads`: added the optional property `items/items/root/attachments/items/threat` to the response with the `200` status
- `PATCH /webhooks/{webhookId}`: added the new optional request property `bearerToken`
- `PATCH /webhooks/{webhookId}`: added the required property `bearerTokenSet` to the response with the `200` status
- `POST /webhooks/{webhookId}/resume`: added the required property `bearerTokenSet` to the response with the `200` status
- `POST /webhooks/{webhookId}/secret`: added the required property `webhook/bearerTokenSet` to the response with the `200` status
- `GET /workspace/app-icons/{icon}`: endpoint added
- `GET /workspace/app-manifest`: endpoint added
- `POST webhook:accountReached`: added the new optional `header` request parameter `Authorization`
- `POST webhook:messagePosted`: added the new optional `header` request parameter `Authorization`
- `POST webhook:slashCommand`: added the new optional `header` request parameter `Authorization`
- `POST /endpoints/integrations/hooks/{webhookId}`: added the optional property `attachments/items/scan` to the response with the `201` status
- `POST /endpoints/integrations/hooks/{webhookId}`: added the optional property `attachments/items/threat` to the response with the `201` status

## [0.4.2] - 2026-12-15

### Upgrade

- A Compose host that runs v0.4.1 upgrades with `deploy.sh release
  v0.4.2` alone. `deploy.sh verify` now checks for cosign v3 or later,
  which a host already uses to verify v0.4.1's signatures; a new host
  installs the pinned binary (deploy/OPERATIONS.md, Deploy a release).
- The smoke test waits until the address presents a trusted
  certificate, up to `SMOKE_TLS_WAIT` seconds (new; default 60, 300 for
  `deploy.sh install`), also after an automatic rollback: behind Traefik
  a release or rollback no longer fails on Traefik's default
  certificate in the seconds after the stack starts. `SMOKE_TLS_WAIT`
  and `SMOKE_SCRAPE_WAIT` now take only whole seconds from 0 to 86400
  without a leading zero (not `2m`, `08` or `-5`, which v0.4.1 took):
  `install`, `release` and `smoke` refuse another value before they
  change anything, and `rollback` warns and uses the default. On a
  v0.4.1 host with such a value, v0.4.2's smoke test refuses it and the
  release rolls back to v0.4.1 by itself; with whole seconds it
  upgrades.
- Kubernetes: a shared platform runs
  `deploy/kubernetes/cluster.sh <cluster overlay> v0.4.2` with the
  cluster administrator's credential before it deploys the instances, as
  a scripted step of its rollout (deploy/OPERATIONS.md, Many instances on
  one platform). It applies OpenSandbox 1.3.0's CRDs and the Role and
  RoleBinding `deployer-cluster-release`, with which the instances'
  deployers read its record; `deploy.sh` refuses an instance until it
  ran, and names kubectl's error when it cannot read the record. The
  cluster overlay is the platform's copy of
  `deploy/kubernetes/overlays/cluster`, new in this release, with its
  RuntimeClass and its deployers' accounts as the RoleBinding's subjects
  (the example's two patches); no Role is added by hand. A single
  instance with its own CRDs needs no step.

### Changed

- MCP connectors no longer follow a redirect to another origin. A
  connector whose server URL redirects to another host stops
  connecting: set the final URL.
- Aiyori's MCP endpoint answers with the standard JSON-RPC codes where
  it sent 0: -32603 for an internal error of a request and -32600 for a
  request before initialize. A tool's own failure is still a tool error.
- The images run Redis 8.12.2 (security fixes), OpenSandbox 1.3.0 with
  execd kept out of the sandbox's init, the OpenTelemetry collector
  0.166, the blackbox exporter 0.30 and a new distroless base.
- The web app's icons come from lucide-react 1.88 with the design
  system 0.60.1; a few icons were redrawn upstream.
- Building the web app or the handbook from source needs Node 26.

### Fixed

- On an iPhone, Save and Cancel of a message being edited stay above
  the keyboard again, and starting an edit brings the message into view
  from its first line.
- Deploying behind Traefik: the smoke test waits until Traefik routes
  to the new web container and presents the trusted certificate, also
  in an automatic rollback, and `deploy.sh install` waits up to five
  minutes for the first Let's Encrypt certificate.
- `deploy.sh verify` names a cosign older than v3 instead of reporting
  no signatures, and no longer calls a release of main "not on main" on
  a busy host. The cosign install steps pin v3.1.6 and stop on a wrong
  checksum.
- Contributions: a commit under Dependabot's name skips the sign-off
  only when it changes dependency versions and digests alone, a renamed
  file counts under both its paths, and a commit message can no longer
  hide its commit from the sign-off check. CI checks that every pinned
  GitHub Action is the commit of the version its comment names.

## [0.4.1] - 2026-12-13

The first public release. Aiyori is a team chat in which people and AI
assistants work in the same channels, threads and direct messages, run
on your own server with Docker Compose or on Kubernetes.

Aiyori is source-available under the PolyForm Internal Use License 1.0.0
with an additional permission
([LICENSE](https://github.com/data-insights-ai/aiyori/blob/v0.4.1/LICENSE)):
an organization may use, modify and self-host it for itself, including
accounts for its customers, partners or guests. Operating, hosting,
installing or reselling it for another organization needs a commercial
license from datAInsights GmbH (sales@data-insights.ai).

Where to start: the homepage and handbook at
<https://data-insights-ai.github.io/aiyori/> (every instance also serves
its handbook at `/docs/`),
[Install Aiyori on a server](https://github.com/data-insights-ai/aiyori/blob/v0.4.1/docs/tutorials/install-on-a-server.md)
and
[deploy/OPERATIONS.md](https://github.com/data-insights-ai/aiyori/blob/v0.4.1/deploy/OPERATIONS.md).

The releases before this one were private; their sections below stay
for the hosts that ran them. A new installation starts here.

### Upgrade

- A host upgrades to 0.4.1 from 0.3.1 only (`FROM` in
  `deploy/upgrade.env`), the last private release; update one on 0.3.0
  or older to 0.3.1 first. From 0.3.1 nothing stops.
- `deploy.sh release v0.4.1` now takes the images from
  `ghcr.io/data-insights-ai/` and the signed `images.env` and `deploy/`
  bundle from this repository's GitHub release, all signed by its
  release workflow. Leave `AIYORI_REPOSITORY` unset (a host that set it
  for the private releases removes it).

### Added

- **Homepage:** <https://data-insights-ai.github.io/aiyori/> says what
  Aiyori is and does and carries the handbook of `main`, published from
  this repository on every change.

### Fixed

- **Images:** `age` in aiyori-postgres and Caddy in aiyori-web are built
  with the fixed releases of their dependencies, so the images carry no
  known high vulnerability with a fix (golang.org/x/crypto v0.60.0,
  github.com/klauspost/compress v1.20.2, golang.org/x/net v0.62.0); the
  web image's scan accepts no exception any more.
- **Backups (Compose):** a release that stops the api and the work role
  first, and `deploy.sh rollback`, refused every good backup whose dump
  was larger than a pipe's buffer as one that "does not decrypt or
  read". They accept it again; a wrong identity or a damaged backup is
  still refused.

## [0.4.0] - 2026-12-13

Tagged, never released: its release scan stopped on known
vulnerabilities in the images' `age` and Caddy, so no images or bundle
exist for it. Everything it holds ships in 0.4.1.

## [0.3.1] - 2026-12-13

### Upgrade

- Compose hosts: from this release each backup also holds the host's
  secrets (`secrets.tar.gz.age`), encrypted to the backup key like the
  dump, so the separate copy of `deploy/compose/.state/secrets/` is no
  longer needed after a rotation or a release that adds a secret. Keep
  the age identity apart from the backups; it alone restores them. Keep
  the copy made for the backups taken by 0.3.0 and before until the last
  of them expires: they hold no secrets. A restore puts the backup's
  secrets back with `restore_secrets` (OPERATIONS, Backup and restore);
  where the host's differ, it keeps them in
  `.state/secrets.replaced-<time>`. Kubernetes keeps its keys in the
  secret store as before.

### Added

- **Backups carry their secrets (Compose):** each backup also holds the
  host's secrets, encrypted to the backup key like the dump, and a
  restore or rollback puts them back. A backup's secrets part that holds
  anything but regular files (links, directories, devices) is refused
  before anything stops (ADR 0036)

## [0.3.0] - 2026-12-13

### Upgrade

- 0.3.0 upgrades only from 0.2.1 (`FROM` in `deploy/upgrade.env`): a
  host on 0.2.0 or older deploys 0.2.1 first; `deploy.sh` refuses it
  otherwise.
- The upgrade stops the api and the work role before the migrations
  (`deploy/upgrade.env`): `rekey` moves the AI provider keys and remote
  connectors' tokens from `AI_KEYS_KEK` to the new AI keys' pair, which
  the release before cannot open. On Compose, `deploy.sh` creates the
  pair; on Kubernetes it pushes it into the secret store, or run
  `deploy/kubernetes/secrets.sh <dir> <namespace>` before the deploy.
  Once `rekey` logged no failure, empty `ai_keys_kek` and
  `ai_keys_keks_older`, keeping a copy with the backups until the last
  dump from before the upgrade expires (OPERATIONS, Key-encryption keys).
- Both roles need the new secret `audit_target_key` and do not start
  without it: `secrets.sh` creates it on Compose and `deploy.sh` in a
  Kubernetes secret store; on a cluster without a store run
  `deploy/kubernetes/secrets.sh <dir> <namespace>` before the deploy.
  The work role hands its audit entries to the api and keeps no right on
  the audit schema (OPERATIONS, Audit).
- On every Compose host, before the next backup or release: install
  `age` and `jq` (`apt install age jq`), make the backup key on another
  machine (`age-keygen -o aiyori-backup.key`) and write its public key to
  `deploy/compose/.state/backup-recipients.txt`. The upgrade from 0.2.1
  runs the host's old `deploy.sh`, whose backup is still unencrypted and
  needs no key; from then on `backup.sh` encrypts to it, and without it
  the daily cron backup fails and the next `deploy.sh release` refuses.
  Delete that last plaintext backup
  (`/var/backups/aiyori/<date>-before-<tag>`) once a rollback to it is no
  longer needed. Keep the identity file with the secrets, off the host;
  a release that stops the one before needs it in `BACKUP_IDENTITY`
  (OPERATIONS, Backup and restore). `gh` is no longer needed on a host;
  sign it out (`gh auth logout`).
- On Kubernetes, before the next deploy of an instance overlay: make the
  instance's backup key on the operator's machine (`age-keygen`), put
  its public key in the overlay's ConfigMap `backup-recipients`
  (`backup-recipients.txt`), keep the identity off the cluster and name
  it in `BACKUP_IDENTITY` for the deploy, install `age` there, and let
  the deploying credential get and create `pods/exec` and `pods/attach`
  in the namespace. `deploy.sh` refuses an overlay without a key; the
  rollback dump is now encrypted to it (OPERATIONS, Backup and restore).
- Each sandbox server has its own API key. On Compose, `secrets.sh`
  makes the four new keys at the deploy; delete
  `.state/secrets/opensandbox_api_key` and
  `.state/secrets/opensandbox_internet_api_key` once a rollback to the
  release before is no longer needed. On Kubernetes with a secret store,
  create `aiyori/opensandbox_1_api_key`, `aiyori/opensandbox_2_api_key`,
  `aiyori/opensandbox_internet_1_api_key` and
  `aiyori/opensandbox_internet_2_api_key` (64 hex digits each) before the
  deploy, and after it delete the old ones:
  `kubectl -n aiyori delete externalsecret opensandbox-api-key opensandbox-internet-api-key`
  (their Secrets go with them). With plain Secrets, run
  `deploy/kubernetes/secrets.sh <dir> <namespace>` before the deploy and
  delete the Secrets `opensandbox-api-key` and
  `opensandbox-internet-api-key` after it.
- On Compose, every service has a CPU limit. Four are settings in
  `deploy/compose/.env`: `POSTGRES_CPUS` (default 4), `API_CPUS` (4),
  `WORK_CPUS` (2) and `WEB_CPUS` (2). On a host with fewer CPUs than a
  limit, `deploy.sh start` refuses (Docker would not create the
  container): set it to at most the host's CPUs before the upgrade. On a
  larger host the api and PostgreSQL are capped at 4 CPUs where they had
  no limit; raise their settings when `docker stats` shows them at the
  limit (OPERATIONS, Sizing).
- On Compose behind Traefik, when `TRAEFIK_NETWORK` holds other
  containers than Traefik and web: move to a network of Traefik and
  Aiyori alone first, and set `TRAEFIK_NETWORK` and `TRAEFIK_ADDRESS` to
  it; `deploy.sh start` refuses a shared one (OPERATIONS, Behind a
  reverse proxy).
- On every Compose host, add by hand the firewall rules that keep the
  `egress` network from the host, its LAN and the cloud metadata service;
  no script sets them. Try them on a test host first, then on each
  production host (OPERATIONS, Outbound connections, Private addresses).
- New setting `SWITCHED_OFF` holds kill switches off on a process
  (OPERATIONS, Kill switches); a name in it that is no switch stops the
  api or the work role from starting.
- Dashboards and alerts of your own on `aiyori_jobs_*`,
  `aiyori_outbox_*` and `aiyori_certificate_*` switch to rho-kit's
  names: `riverqueue_oldest_due_job_age_seconds`,
  `riverqueue_discarded_jobs`, `outbox_oldest_pending_age_seconds` and
  `tls_certificate_expiry_timestamp_seconds`, whose label is
  `certificate="leaf"` (was `"workload"`) or `"ca"`. The shipped rules
  use them already.
- MCP sign-in with OAuth is on after the upgrade: migration identity
  00023 sets `mcp_oauth` to `on` for the workspace, so any MCP client
  may register itself (Dynamic Client Registration) and lead people to
  the consent page. An admin who does not want that sets
  **Administration → Workspace → AI tools over MCP** to "Registered
  tools and listed hosts" or "Off" (`mcpOAuth`: `hosts` or `off`). Tools
  reading for their owner when asked is on as well (`mcpOwnerReading`).
- On a workspace with SSO only, members who never signed in through the
  provider and whose passkeys turning SSO only on deleted need a
  recovery invitation after the upgrade: 0.2.1 took them over by address
  at their first sign-in through the provider, 0.3.0 no longer does,
  because a provider an admin controls could do the same. An admin
  sends it under Administration → People, **Send recovery invitations**;
  it goes by mail to a confirmed address, and the member accepts it by
  signing in through the provider. A member with an unconfirmed address,
  and an admin, gets the operator's `aiyori invite` instead. A recovery,
  and under SSO only every invitation, is accepted through a provider
  only when its answer vouches for exactly the invited address.
- Moving to another identity provider over SCIM: a member whose
  `externalId` changes is signed out and loses their API keys, so they
  sign in again and make new keys. A new `externalId` for an admin or a
  compliance account is refused (409); hand the account over again
  under the new id (Administration → Provisioning (SCIM), "Hand over an
  existing account") before the provider syncs it.
- A write of an assistant in mail, calendar or Drive that a person
  confirmed before the upgrade and that had not run yet does not run:
  the api now runs such a call only on a yes it recorded itself. The
  assistant reads that it did not run and can ask again.
- An API key with `assistant:write` no longer approves an assistant's
  call that waits for its person, and an API key can no longer remove an
  assistant rule other than a trust rule or loosen the trust policy
  (Breaking, below).
- Webhooks answer differently: rotating the secret of a webhook an
  admin created needs an admin, so a channel owner's key or session
  gets 403 (`rotateWebhookSecret`); a channel holds at most 20 webhooks,
  and creating one more gets 409; posting to a paused incoming webhook
  gets 409 until a channel owner resumes it. Scripts that rotate or
  create webhooks with a channel owner's key, or post through one that
  may pause, handle these answers.
- Defaults that act on existing data at the first run:
  - Drafts last saved over 90 days ago are deleted (`DRAFT_MAX_AGE`,
    default `2160h`).
  - Uploads stay within 10 GiB per account and 1 TiB per workspace
    (`UPLOAD_QUOTA_ACCOUNT_GB`, `UPLOAD_QUOTA_WORKSPACE_GB`, `0` for no
    limit), counting the files there are; an upload past them gets 413.
  - The workspace keeps at most 2000 custom emoji and a person adds at
    most 200 (`EMOJI_MAX`, `EMOJI_MAX_PER_PERSON`); past them adding
    one gets 409, the emoji there are stay.
  - A channel owner's webhook whose creator was disabled or left its
    channel pauses within 15 minutes, also when that happened before
    the upgrade; the channel's other owners are notified and resume it.
    A webhook an admin created does not pause.

### Breaking

For clients of the REST API and of MCP's `call_api`:

- `decideAssistantConfirmation` with `confirm: true`, and approving a
  call through A2A or AG-UI, needs an API key with
  `assistant-confirmation:write`; a key with `assistant:write` alone
  gets 403 where it got 200. For an agent that must approve calls, make
  a new key that also has `assistant-confirmation:write` and revoke the
  old one. Refusing a call and answering a question still need only
  `assistant:write`.
- `deleteAssistantHook` for any rule other than a trust rule, and
  `setAssistantTrustPolicy` with a policy that allows more than the
  current one, answer 403 to an API key. Do these in a browser session
  (Settings → AI); revoking trust rules and narrowing the policy still
  work with a key.
- The five **Breaking** lines for `POST /invites` under API changes
  need nothing: a refused row's `problem` keeps the fields of a problem
  detail (`type`, `title`, `status`, `detail`, `instance`) and gains
  `reason` (`InviteProblem`).

### Added

- **MCP and AI tools:**
  - **AI tools connect over MCP with a sign-in** (docs/explanation/mcp-oauth.md). An MCP
    client needs only `https://<host>/api/v1/mcp`: it opens Aiyori, the
    person picks which of their own service accounts it acts as, unticks
    what it should not do, may limit channels and sets an end, and no
    key is copied. Aiyori is the OAuth 2.1 authorization server (PKCE
    S256, hourly access tokens valid only at the MCP endpoint, rotating
    refresh tokens; a refresh token used twice ends the grant), with new
    routes `/api/v1/oauth/token`, `/register` and `/revoke` and the
    documents `/.well-known/oauth-authorization-server` and
    `/.well-known/oauth-protected-resource`, which the web container
    routes to the api. A tool reads with its owner's memberships only
    when the owner says yes (`requestOwnerAccess`, `decideOwnerAccess`),
    only in the grant's channels, and asks at most 20 times a day; a
    standing yes needs a recent sign-in. Workspace settings: `mcpOAuth`
    (`on` by default, `hosts`, `off`), `mcpOAuthHosts` (the hosts of
    client ID documents allowed under `hosts`) and `mcpOwnerReading` (on
    by default). Admins register clients in advance under
    **Administration** (`createOAuthClient`, with a recent sign-in);
    registering or changing one mails every admin, and a new connection
    or added permission mails the account's owner. The audit log records
    consents, owner access, registrations and ended grants. Over 2000
    registrations in an hour raise `OAuthRegistrationsHigh`
    (OPERATIONS, OAuth registrations high).
  - **Your AI tool proposes, you send.** A service account of your own
    can propose a message instead of posting it (`propose_message` over
    MCP, `proposeMessage` over HTTP). Only you see the proposal, at the
    top of Aiyori, with where its links lead, and you send it as the
    tool, edit it first, or discard it. At most 20 wait per tool, each
    for at most 7 days, and they go when the account is disabled.
    Sending one is audited (`message_proposal.sent`). New operations:
    `listMessageProposals`, `getMessageProposal`,
    `sendMessageProposal`, `discardMessageProposal`; the event
    `message-proposals.changed` on your own topic.
  - **Retries without doubles.** A POST whose answer holds no content
    (ids, flags, counts, times, states) or is about a posted message
    takes an `Idempotency-Key`: the same key, body and caller within 24
    hours gets the first answer, the key with another body 422, a key
    still being answered 409. Creating a channel, reminder, scheduled
    message, assistant, group or hold with a key answers a retry with
    what it created, read again as the caller; once that is deleted or
    out of reach, 410. The MCP tools `call_api`, `send_message`,
    `schedule_message` and `remind_me` take an `idempotency_key`.
- **Service accounts and webhooks:**
  - **Service accounts of your own for your AI tools.** Under
    **Settings → Service accounts** everyone creates an account such as
    `@Grok` instead of using their personal key: it posts as itself,
    shown as "App of" its owner, people can write to it directly and
    mention it, and its keys start with access to conversations only.
    Only its owner adds it to a channel, one the owner is in, and issues
    its keys; it creates no channel, leaves a channel with its owner and
    is disabled with them. At most 5 enabled and 25 in all per person.
    Admins see the owner under **Administration → Service accounts**,
    can disable any, and decide in the workspace rules whether everyone
    or only admins create them (`serviceAccountCreation`, everyone by
    default). A person's data export lists their service accounts, their
    keys and webhooks, and their tools' proposals. New operations:
    `listMyServiceAccounts`, `disableMyServiceAccount`; directory
    entries and profiles say with `directable` whom one may write to
    directly, while `addable` keeps saying whom one may add to a
    channel.
  - **Webhooks for service accounts.** The owner of a service account,
    or an admin for the workspace's, sets one webhook URL (**Settings →
    Service accounts**, `setServiceAccountWebhook`, from a fresh browser
    session); Aiyori posts a signed `accountReached` call when someone
    writes to the account directly, mentions it or replies in a thread
    it follows. Messages of service accounts and assistants send none.
  - **Webhooks pause when their creator loses access.** A channel
    owner's webhook whose creator was disabled or left the channel
    queues and sends nothing and refuses posts (409); the channel's
    other owners are notified. An owner of the channel or an admin
    resumes it (`resumeWebhook`) and becomes its creator. A webhook an
    admin created or set the URL of belongs to the workspace and does
    not pause. The audit log records `webhook.paused` and
    `webhook.resumed`.
- **Sign-in and SSO:** **Confirm it's you, without signing out.** A
  change that needs a recent sign-in (inviting an admin, changing a role
  or the sign-on, creating a key, deleting your account) opens a dialog:
  a passkey confirms in place, single sign-on returns to the same page.
  API: `beginLogin` takes `confirm: true`; `listMySignOnLinks` names
  each link's `providerId`.
- **Files and quotas:** uploads have a storage quota per account and per
  workspace, custom emoji have caps, and drafts not saved for
  `DRAFT_MAX_AGE` are deleted (settings and defaults under Upgrade).
  `listCustomEmoji` takes `limit` and `cursor`.
- **Admin and compliance:**
  - **Kill switches.** An admin switches a misbehaving module off at
    once under **Administration → Kill switches** or over the API and
    MCP (`listSwitches`, `setSwitch`): every feature module except holds
    and encryption, and the assistants' runs, web search, remote
    connectors and sandboxes on their own. While a module is off its
    operations answer 503 with `Retry-After`, its slash commands and
    tools are not offered, what outside senders deliver to it (webhooks,
    SCIM, Google push) is refused, and its queued jobs wait in order.
    Work under way finishes. Each change is audited (`switch.changed`)
    and reaches every process at once, besides a reread every
    `SWITCHES_REREAD` (5 minutes).
  - The people page marks an address nobody confirmed (`emailConfirmed`).
- **Web app:**
  - **Sign out and forget this device** in the account menu removes the
    device on the server and deletes its encryption databases. A
    guest's sign-out always does this.
  - After three failed realtime connects in a row the page shows "Live
    updates paused", refetches what it shows when you return to the tab
    or come back online, and refetches what it could not recover once
    realtime is back.
- **Deployment and operations:** release images for linux/arm64 as well
  as linux/amd64, under one digest per image.

### Changed

- **Service accounts and webhooks:** a webhook receiver whose answers
  each take more than half the call timeout (5 s) counts as failing:
  after five such answers in a row its deliveries wait a minute. A
  receiver whose address the egress rules refused five times in a row
  waits the same way. A channel holds at most 20 webhooks, and a webhook
  with 500 deliveries waiting fails the next one at once.
- **Deployment and operations:**
  - A host checks and downloads a release without a GitHub account;
    `GH_TOKEN`, read-only, only lifts the rate limit.
  - Every Compose service has a CPU limit (Upgrade).
  - The shipped alerts read rho-kit's metric names (Upgrade).
- **Web app:** the sign-in page loads only the texts it shows, 59 kB
  less before the first screen.

### Fixed

- **Chat and threads:**
  - Reading a thread you do not follow keeps your place and stops its
    waiting push, without making you follow it (`markThreadRead`;
    migrations chat 00037 and 00038, nothing to do).
  - An edit of a quote or forward keeps the quoted words as their author
    wrote them and changes only the comment after them; an edit of the
    quoted lines gets 422.
  - Two tabs that set up a new device at the same time keep one sealing
    key, so what the first tab sealed still opens.
- **Files and quotas:** a progressive JPEG upload can no longer take
  hundreds of megabytes for its thumbnail: each decode is bounded at
  160 MiB, and a larger image keeps no thumbnail. An upload still being
  stored or scanned can no longer be attached to a message.
- **MCP and AI tools:** an assistant answers a message posted with an
  API key or by a guest; the answer failed with "permission denied".
- **Service accounts and webhooks:** one slow or flooded webhook no
  longer stalls everyone's deliveries: they go out four at a time and
  never two of one webhook at once. Link previews take turns per
  channel in the same way.
- **Deployment and operations:** a reconnect storm queues its presence
  updates instead of multiplying the load on Redis and PostgreSQL, a
  person whose update was dropped is shown online again at the next
  renewal, and a panic in one update no longer stops the api.
- **Web app:**
  - "/" outside a text field starts a command and no longer jumps to a
    search field; Ctrl+K still opens the quick switcher.
  - A page whose parts or texts fail to load says so and offers to try
    again instead of staying empty; started offline, the offline page
    shows at once.

### Security

- **Sign-in and SSO:**
  - A sign-on through a provider claims an account by its address only
    when an import created it and nobody signed in to it yet. 0.2.1 also
    handed over members whose passkeys SSO only removed or whose
    provider was deleted; an admin recovers them now (Upgrade). A
    sign-on for the address of an account in use is refused, and every
    admin gets a mail, at most once a day per address.
  - Under SSO only an admin's recovery of a member is accepted only by
    signing in through a provider, and a recovery, and under SSO only
    every invitation, links a provider account only when the provider
    vouches for exactly the invited address. Under SSO only a member's
    invitation is refused before anything about the address is read, so
    it tells nothing about existing accounts. A refused invitation row
    says why (`reason`).
  - A provider no longer re-enables an account an admin disabled by
    hand.
  - A leaked SCIM token can no longer take over an admin by changing
    `externalId`: for admin and compliance accounts it is refused, and
    any moved link ends the account's sessions and API keys and is
    audited (`scim.user_relinked`). The SCIM discovery routes answer
    only the connection's token.
  - A repeated import adds people only to the channels that run created,
    and an existing account matched by its address joins as a member,
    not as the channel's owner.
- **MCP and AI tools:**
  - The api no longer holds a key that opens AI provider keys or remote
    connectors' tokens: it seals them with a public key, and only the
    work role opens them, which now also revokes a deleted connection's
    tokens. A remote connector's token is bound to the endpoints and the
    server address its connection signed in with and goes nowhere else.
    Built-in connectors' and meeting feeds' tokens, which the api uses,
    are under `SECRETS_KEK`.
  - The api runs an assistant's write to a person's calendar, Drive,
    documents or mail only when it recorded their yes to exactly that
    call itself or finds a trust rule that allows it, and it alone counts
    the rule's hourly caps. A run spends only the budget of trust rules
    in its own chain.
  - In a conversation others wrote in, an assistant asks before a web
    search, a connector read or another outbound call that sends more
    than the asker's own words; slash commands refuse such a call. A
    link that only a tool result named counts as a new destination and
    goes to the judge first.
  - The audit log keeps only a judged call's verdict, not the judge's
    reason, and a workspace path an assistant chose only as a hash
    (`AUDIT_TARGET_KEY`); paths recorded before the upgrade do not match
    later ones. A confirmed call is audited even when its "always" rule
    cannot be stored.
  - Sandboxes: each server has its own API key (Upgrade). The docker
    proxy passes a request body only for checked creates and file
    copies and shows less of the daemon; `DOCKER_PROXY_MAX_STORAGE_MIB`
    bounds a sandbox's disk where Docker can (overlay2 on xfs with
    pquota). A script's output hides the run's key also when printed
    base64, hex or URL-encoded.
- **Service accounts and webhooks:**
  - Only an admin rotates the secret of a webhook an admin created; a
    channel owner could obtain a token with its rights.
  - To channel owners who are not admins, the delivery log shows a
    delivery the egress rules refused like a timeout ("could not
    deliver") and retries it on the same schedule, so it no longer
    tells which internal addresses exist. Admins see the reason.
- **Chat and threads:**
  - A deleted account's private or end-to-end encrypted channel passes
    to its longest-standing remaining member who is an enabled person
    and no guest, and is archived when there is none; before, every
    admin became its owner and member. A public channel still passes to
    the admins. Each hand-over leaves a system message (kind `owner`)
    and an audit entry.
  - While a group managed by hand is linked to a private channel, only
    its creator changes its members, so an admin no longer enters the
    channel through it.
  - Joining a channel, or adding a member or a group, checks the channel
    again in its transaction, so a channel made private or archived a
    moment before is not entered.
  - In an announcement channel only those who may pin also unpin.
  - Posting with a message id into a channel one may not read answers
    404 and no longer tells whether the id is taken.
  - Guests no longer read anyone's do not disturb.
  - Registering another account's push endpoint gets 409 and no longer
    takes over its notifications.
  - Links whose query or path holds a common token shape (JWT, base64 or
    percent-encoded tokens, parameters named like token, sig, code, key,
    secret or auth) get no preview.
  - A started call's join link opens only when it is https.
- **Admin and compliance:**
  - The free-text reasons of legal hold steps and hold settings changes
    are kept with the hold and read by compliance accounts only
    (`listHoldSteps`, `listHoldSettingsSteps`); the audit log, which
    admins read, names the step by its id. Entries written before keep
    their reasons until their retention.
  - A legal hold keeps the reactions, acknowledgements and answers of
    the messages it covers when they are taken back or the message is
    deleted, and its export lists them.
  - The work role holds no audit key and no right on the audit schema:
    it hands its entries to the api, which chains them (`handedBy:
    work`) and names a person only for a run they asked for.
    `audit-verify` now fails on entries removed without a cut signed
    by `audit-cut` and on entries of the wrong login; hosts that pruned
    before pass with a warning until their next `audit-prune`.
- **Deployment and operations:**
  - Backups on Compose and Kubernetes are encrypted with age to the
    operator's public key (Upgrade). A rollback checks that the backup
    decrypts and reads before it stops anything or drops the database.
  - The internal CA rolls over by itself before it ends, and workload
    certificates last 30 days (renewed at 10) instead of 90, on Compose
    and Kubernetes alike, which bounds a copied workload key to a month.
    `InternalCAExpiring` warns 28 days before a CA ends that did not
    roll over; `CertificateExpiring` warns 7 days before a workload
    certificate ends.
  - Behind Traefik, Aiyori starts only on a network of its own with
    Traefik, so no other container can pose as Traefik and forge client
    addresses (Upgrade).
  - A release is built only from a commit on which CI passed, and a
    version is published once, so a re-run never signs other images
    under the same tag.
  - Go 1.27.5 and golang.org/x/net v0.64.0 close seven reported
    vulnerabilities.
- **Web app:**
  - The page requires Trusted Types and allows scripts, workers and
    frames only as it uses them; `Permissions-Policy` turns off every
    browser feature but the microphone. `deploy.sh`'s smoke test checks
    that the app is served with its policy.
  - The app leaves only for http, https and an app's private-use scheme,
    never for a `javascript:` or `data:` address handed to it, and drops
    realtime events of a wrong shape.
  - Failure reports of the encryption engine carry its error kind only,
    never its message, which can quote ids or decrypted text.

### API changes

- **Breaking:** `POST /invites`: removed the optional property `items/items/problem/detail` from the response with the `200` status
- **Breaking:** `POST /invites`: removed the optional property `items/items/problem/instance` from the response with the `200` status
- **Breaking:** `POST /invites`: removed the required property `items/items/problem/status` from the response with the `200` status
- **Breaking:** `POST /invites`: removed the required property `items/items/problem/title` from the response with the `200` status
- **Breaking:** `POST /invites`: removed the required property `items/items/problem/type` from the response with the `200` status
- **Warning:** `GET /audit-events`: added the new `message_proposal.sent` enum value to the `items/items/action` response property for the response status `200`
- **Warning:** `GET /audit-events`: added the new `oauth.consented` enum value to the `items/items/action` response property for the response status `200`
- **Warning:** `GET /audit-events`: added the new `oauth.owner_access_decided` enum value to the `items/items/action` response property for the response status `200`
- **Warning:** `GET /audit-events`: added the new `oauth.owner_access_requested` enum value to the `items/items/action` response property for the response status `200`
- **Warning:** `GET /audit-events`: added the new `oauth.owner_read` enum value to the `items/items/action` response property for the response status `200`
- **Warning:** `GET /audit-events`: added the new `oauth.refused` enum value to the `items/items/action` response property for the response status `200`
- **Warning:** `GET /audit-events`: added the new `oauth_client.changed` enum value to the `items/items/action` response property for the response status `200`
- **Warning:** `GET /audit-events`: added the new `oauth_client.deleted` enum value to the `items/items/action` response property for the response status `200`
- **Warning:** `GET /audit-events`: added the new `oauth_client.registered` enum value to the `items/items/action` response property for the response status `200`
- **Warning:** `GET /audit-events`: added the new `oauth_grant.ended` enum value to the `items/items/action` response property for the response status `200`
- **Warning:** `GET /audit-events`: added the new `scim.user_relinked` enum value to the `items/items/action` response property for the response status `200`
- **Warning:** `GET /audit-events`: added the new `switch.changed` enum value to the `items/items/action` response property for the response status `200`
- **Warning:** `GET /audit-events`: added the new `webhook.paused` enum value to the `items/items/action` response property for the response status `200`
- **Warning:** `GET /audit-events`: added the new `webhook.resumed` enum value to the `items/items/action` response property for the response status `200`
- **Warning:** `GET /audit-events/export`: added the new `message_proposal.sent` enum value to the `items/action` response property for the response status `200`
- **Warning:** `GET /audit-events/export`: added the new `oauth.consented` enum value to the `items/action` response property for the response status `200`
- **Warning:** `GET /audit-events/export`: added the new `oauth.owner_access_decided` enum value to the `items/action` response property for the response status `200`
- **Warning:** `GET /audit-events/export`: added the new `oauth.owner_access_requested` enum value to the `items/action` response property for the response status `200`
- **Warning:** `GET /audit-events/export`: added the new `oauth.owner_read` enum value to the `items/action` response property for the response status `200`
- **Warning:** `GET /audit-events/export`: added the new `oauth.refused` enum value to the `items/action` response property for the response status `200`
- **Warning:** `GET /audit-events/export`: added the new `oauth_client.changed` enum value to the `items/action` response property for the response status `200`
- **Warning:** `GET /audit-events/export`: added the new `oauth_client.deleted` enum value to the `items/action` response property for the response status `200`
- **Warning:** `GET /audit-events/export`: added the new `oauth_client.registered` enum value to the `items/action` response property for the response status `200`
- **Warning:** `GET /audit-events/export`: added the new `oauth_grant.ended` enum value to the `items/action` response property for the response status `200`
- **Warning:** `GET /audit-events/export`: added the new `scim.user_relinked` enum value to the `items/action` response property for the response status `200`
- **Warning:** `GET /audit-events/export`: added the new `switch.changed` enum value to the `items/action` response property for the response status `200`
- **Warning:** `GET /audit-events/export`: added the new `webhook.paused` enum value to the `items/action` response property for the response status `200`
- **Warning:** `GET /audit-events/export`: added the new `webhook.resumed` enum value to the `items/action` response property for the response status `200`
- **Warning:** `GET /channels/{channelId}/messages`: added the new `owner` enum value to the `items/items/system/kind` response property for the response status `200`
- **Warning:** `POST /channels/{channelId}/messages`: added the new `owner` enum value to the `system/kind` response property for the response status `201`
- **Warning:** `GET /channels/{channelId}/pins`: added the new `owner` enum value to the `items/items/message/system/kind` response property for the response status `200`
- **Warning:** `POST /invites`: the `items/items/problem` response's property `type` changed from `object` to `any` for status `200`
- **Warning:** `GET /me/export`: added the new `message_proposal.sent` enum value to the `auditEvents/items/action` response property for the response status `200`
- **Warning:** `GET /me/export`: added the new `oauth.consented` enum value to the `auditEvents/items/action` response property for the response status `200`
- **Warning:** `GET /me/export`: added the new `oauth.owner_access_decided` enum value to the `auditEvents/items/action` response property for the response status `200`
- **Warning:** `GET /me/export`: added the new `oauth.owner_access_requested` enum value to the `auditEvents/items/action` response property for the response status `200`
- **Warning:** `GET /me/export`: added the new `oauth.owner_read` enum value to the `auditEvents/items/action` response property for the response status `200`
- **Warning:** `GET /me/export`: added the new `oauth.refused` enum value to the `auditEvents/items/action` response property for the response status `200`
- **Warning:** `GET /me/export`: added the new `oauth_client.changed` enum value to the `auditEvents/items/action` response property for the response status `200`
- **Warning:** `GET /me/export`: added the new `oauth_client.deleted` enum value to the `auditEvents/items/action` response property for the response status `200`
- **Warning:** `GET /me/export`: added the new `oauth_client.registered` enum value to the `auditEvents/items/action` response property for the response status `200`
- **Warning:** `GET /me/export`: added the new `oauth_grant.ended` enum value to the `auditEvents/items/action` response property for the response status `200`
- **Warning:** `GET /me/export`: added the new `owner` enum value to the `messages/items/system/kind` response property for the response status `200`
- **Warning:** `GET /me/export`: added the new `scim.user_relinked` enum value to the `auditEvents/items/action` response property for the response status `200`
- **Warning:** `GET /me/export`: added the new `switch.changed` enum value to the `auditEvents/items/action` response property for the response status `200`
- **Warning:** `GET /me/export`: added the new `webhook.paused` enum value to the `auditEvents/items/action` response property for the response status `200`
- **Warning:** `GET /me/export`: added the new `webhook.resumed` enum value to the `auditEvents/items/action` response property for the response status `200`
- **Warning:** `GET /messages`: added the new `owner` enum value to the `items/items/system/kind` response property for the response status `200`
- **Warning:** `GET /messages/{messageId}`: added the new `owner` enum value to the `system/kind` response property for the response status `200`
- **Warning:** `PATCH /messages/{messageId}`: added the new `owner` enum value to the `system/kind` response property for the response status `200`
- **Warning:** `POST /messages/{messageId}/answers`: added the new `owner` enum value to the `system/kind` response property for the response status `201`
- **Warning:** `PATCH /messages/{messageId}/interaction`: added the new `owner` enum value to the `system/kind` response property for the response status `200`
- **Warning:** `POST /messages/{messageId}/interaction/answers`: added the new `owner` enum value to the `system/kind` response property for the response status `200`
- **Warning:** `POST /messages/{messageId}/quotes`: added the new `owner` enum value to the `system/kind` response property for the response status `201`
- **Warning:** `GET /messages/{messageId}/replies`: added the new `owner` enum value to the `items/items/system/kind` response property for the response status `200`
- **Warning:** `GET /saved-messages`: added the new `owner` enum value to the `items/items/message/system/kind` response property for the response status `200`
- **Warning:** `GET /search/messages`: added the new `owner` enum value to the `items/items/message/system/kind` response property for the response status `200`
- **Warning:** `GET /search/workspace`: added the new `owner` enum value to the `items/items/message/system/kind` response property for the response status `200`
- **Warning:** `GET /threads`: added the new `owner` enum value to the `items/items/root/system/kind` response property for the response status `200`
- **Warning:** `POST /endpoints/integrations/hooks/{webhookId}`: added the new `owner` enum value to the `system/kind` response property for the response status `201`
- webhook `accountReached` added
- `POST /assistant-answers/{answerId}/cancel`: added the new optional `header` request parameter `Idempotency-Key`
- `POST /assistant-answers/{answerId}/cancel`: added the non-success response with the status `409`
- `POST /assistant-answers/{answerId}/cancel`: added the non-success response with the status `422`
- `POST /assistants`: added the new optional `header` request parameter `Idempotency-Key`
- `POST /assistants`: added the non-success response with the status `403`
- `POST /assistants`: added the non-success response with the status `409`
- `POST /assistants`: added the non-success response with the status `410`
- `POST /assistants`: added the non-success response with the status `422`
- `GET /audit-events`: added the new enum value `message_proposal.sent` to the `query` request parameter `action`
- `GET /audit-events`: added the new enum value `oauth.consented` to the `query` request parameter `action`
- `GET /audit-events`: added the new enum value `oauth.owner_access_decided` to the `query` request parameter `action`
- `GET /audit-events`: added the new enum value `oauth.owner_access_requested` to the `query` request parameter `action`
- `GET /audit-events`: added the new enum value `oauth.owner_read` to the `query` request parameter `action`
- `GET /audit-events`: added the new enum value `oauth.refused` to the `query` request parameter `action`
- `GET /audit-events`: added the new enum value `oauth_client.changed` to the `query` request parameter `action`
- `GET /audit-events`: added the new enum value `oauth_client.deleted` to the `query` request parameter `action`
- `GET /audit-events`: added the new enum value `oauth_client.registered` to the `query` request parameter `action`
- `GET /audit-events`: added the new enum value `oauth_grant.ended` to the `query` request parameter `action`
- `GET /audit-events`: added the new enum value `scim.user_relinked` to the `query` request parameter `action`
- `GET /audit-events`: added the new enum value `switch.changed` to the `query` request parameter `action`
- `GET /audit-events`: added the new enum value `webhook.paused` to the `query` request parameter `action`
- `GET /audit-events`: added the new enum value `webhook.resumed` to the `query` request parameter `action`
- `GET /audit-events/export`: added the new enum value `message_proposal.sent` to the `query` request parameter `action`
- `GET /audit-events/export`: added the new enum value `oauth.consented` to the `query` request parameter `action`
- `GET /audit-events/export`: added the new enum value `oauth.owner_access_decided` to the `query` request parameter `action`
- `GET /audit-events/export`: added the new enum value `oauth.owner_access_requested` to the `query` request parameter `action`
- `GET /audit-events/export`: added the new enum value `oauth.owner_read` to the `query` request parameter `action`
- `GET /audit-events/export`: added the new enum value `oauth.refused` to the `query` request parameter `action`
- `GET /audit-events/export`: added the new enum value `oauth_client.changed` to the `query` request parameter `action`
- `GET /audit-events/export`: added the new enum value `oauth_client.deleted` to the `query` request parameter `action`
- `GET /audit-events/export`: added the new enum value `oauth_client.registered` to the `query` request parameter `action`
- `GET /audit-events/export`: added the new enum value `oauth_grant.ended` to the `query` request parameter `action`
- `GET /audit-events/export`: added the new enum value `scim.user_relinked` to the `query` request parameter `action`
- `GET /audit-events/export`: added the new enum value `switch.changed` to the `query` request parameter `action`
- `GET /audit-events/export`: added the new enum value `webhook.paused` to the `query` request parameter `action`
- `GET /audit-events/export`: added the new enum value `webhook.resumed` to the `query` request parameter `action`
- `POST /channels`: added the new optional `header` request parameter `Idempotency-Key`
- `POST /channels`: added the non-success response with the status `403`
- `POST /channels`: added the non-success response with the status `409`
- `POST /channels`: added the non-success response with the status `410`
- `POST /channels`: added the non-success response with the status `422`
- `POST /channels/{channelId}/draft-revisions`: added the new optional `header` request parameter `Idempotency-Key`
- `POST /channels/{channelId}/draft-revisions`: added the non-success response with the status `409`
- `POST /channels/{channelId}/draft-revisions`: added the non-success response with the status `422`
- `POST /channels/{channelId}/members`: added the new optional `header` request parameter `Idempotency-Key`
- `POST /channels/{channelId}/members`: added the non-success response with the status `409`
- `POST /channels/{channelId}/members`: added the non-success response with the status `422`
- `POST /channels/{channelId}/read`: added the new optional `header` request parameter `Idempotency-Key`
- `POST /channels/{channelId}/read`: added the non-success response with the status `409`
- `POST /channels/{channelId}/read`: added the non-success response with the status `422`
- `POST /channels/{channelId}/typing`: added the new optional `header` request parameter `Idempotency-Key`
- `POST /channels/{channelId}/typing`: added the non-success response with the status `409`
- `POST /channels/{channelId}/typing`: added the non-success response with the status `422`
- `GET /channels/{channelId}/webhooks`: added the optional property `items/items/pausedAt` to the response with the `200` status
- `POST /channels/{channelId}/webhooks`: added the optional property `webhook/pausedAt` to the response with the `201` status
- `POST /connectors`: added the new optional `header` request parameter `Idempotency-Key`
- `POST /connectors`: added the non-success response with the status `409`
- `POST /connectors`: added the non-success response with the status `422`
- `POST /connectors/{connectorId}/skill-import`: added the new optional `header` request parameter `Idempotency-Key`
- `POST /connectors/{connectorId}/skill-import`: added the non-success response with the status `409`
- `POST /connectors/{connectorId}/skill-import`: added the non-success response with the status `422`
- `POST /demo/visits`: added the optional property `emailConfirmed` to the response with the `200` status
- `GET /directory`: added the optional property `items/items/ownerId` to the response with the `200` status
- `GET /directory`: added the required property `items/items/directable` to the response with the `200` status
- `GET /directory/entries`: added the optional property `items/items/ownerId` to the response with the `200` status
- `GET /directory/entries`: added the required property `items/items/directable` to the response with the `200` status
- `GET /emoji`: added the new optional `query` request parameter `cursor`
- `GET /emoji`: added the new optional `query` request parameter `limit`
- `POST /encryption/channels/{channelId}/commits/{epoch}/skip`: added the new optional `header` request parameter `Idempotency-Key`
- `POST /encryption/channels/{channelId}/commits/{epoch}/skip`: added the non-success response with the status `409`
- `POST /encryption/channels/{channelId}/commits/{epoch}/skip`: added the non-success response with the status `422`
- `POST /encryption/keys/recovered`: added the new optional `header` request parameter `Idempotency-Key`
- `POST /encryption/keys/recovered`: added the non-success response with the status `409`
- `POST /encryption/keys/recovered`: added the non-success response with the status `422`
- `POST /groups`: added the new optional `header` request parameter `Idempotency-Key`
- `POST /groups`: added the non-success response with the status `403`
- `POST /groups`: added the non-success response with the status `409`
- `POST /groups`: added the non-success response with the status `410`
- `POST /groups`: added the non-success response with the status `422`
- `GET /hold-settings/steps`: endpoint added
- `POST /holds`: added the new optional `header` request parameter `Idempotency-Key`
- `POST /holds`: added the non-success response with the status `403`
- `POST /holds`: added the non-success response with the status `409`
- `POST /holds`: added the non-success response with the status `410`
- `POST /holds`: added the non-success response with the status `422`
- `GET /holds/{holdId}/steps`: endpoint added
- `POST /invites`: added `#/components/schemas/Problem, subschema #2` to the `items/items/problem` response property `allOf` list for the response status `200`
- `POST /invites/options`: endpoint added
- `POST /login`: added the optional property `emailConfirmed` to the response with the `200` status
- `POST /login/options`: added optional request body
- `GET /me`: added the optional property `emailConfirmed` to the response with the `200` status
- `GET /me/api-keys`: added the optional property `items/items/client` to the response with the `200` status
- `POST /me/api-keys`: added the optional property `key/client` to the response with the `201` status
- `PUT /me/avatar`: added the required property `directable` to the response with the `200` status
- `GET /me/export`: added the optional property `serviceAccounts` to the response with the `200` status
- `GET /me/export`: added the required property `messageProposals` to the response with the `200` status
- `GET /me/export`: added the required property `serviceAccountWebhooks` to the response with the `200` status
- `PATCH /me/profile`: added the required property `directable` to the response with the `200` status
- `POST /me/push/test`: added the new optional `header` request parameter `Idempotency-Key`
- `POST /me/push/test`: added the non-success response with the status `409`
- `POST /me/push/test`: added the non-success response with the status `422`
- `GET /me/service-accounts`: endpoint added
- `POST /me/service-accounts/{userId}/disable`: endpoint added
- `GET /me/sign-on-links`: added the optional property `items/items/providerId` to the response with the `200` status
- `GET /message-proposals`: endpoint added
- `POST /message-proposals`: endpoint added
- `DELETE /message-proposals/{messageProposalId}`: endpoint added
- `GET /message-proposals/{messageProposalId}`: endpoint added
- `POST /message-proposals/{messageProposalId}/send`: endpoint added
- `POST /messages/{messageId}/answers`: added the new optional `header` request parameter `Idempotency-Key`
- `POST /messages/{messageId}/answers`: added the non-success response with the status `409`
- `POST /messages/{messageId}/answers`: added the non-success response with the status `410`
- `POST /messages/{messageId}/answers`: added the non-success response with the status `422`
- `POST /messages/{messageId}/interaction/answers`: added the new optional `header` request parameter `Idempotency-Key`
- `POST /messages/{messageId}/interaction/answers`: added the non-success response with the status `409`
- `POST /messages/{messageId}/interaction/answers`: added the non-success response with the status `410`
- `POST /messages/{messageId}/interaction/answers`: added the non-success response with the status `422`
- `POST /messages/{messageId}/quotes`: added the new optional `header` request parameter `Idempotency-Key`
- `POST /messages/{messageId}/quotes`: added the non-success response with the status `409`
- `POST /messages/{messageId}/quotes`: added the non-success response with the status `410`
- `POST /messages/{messageId}/quotes`: added the non-success response with the status `422`
- `POST /messages/{messageId}/read`: added the new optional `header` request parameter `Idempotency-Key`
- `POST /messages/{messageId}/read`: added the non-success response with the status `409`
- `POST /messages/{messageId}/read`: added the non-success response with the status `422`
- `POST /messages/{messageId}/translations`: added the new optional `header` request parameter `Idempotency-Key`
- `POST /messages/{messageId}/translations`: added the non-success response with the status `409`
- `POST /messages/{messageId}/translations`: added the non-success response with the status `422`
- `POST /messages/{messageId}/unread`: added the new optional `header` request parameter `Idempotency-Key`
- `POST /messages/{messageId}/unread`: added the non-success response with the status `409`
- `POST /messages/{messageId}/unread`: added the non-success response with the status `422`
- `POST /notifications/read`: added the new optional `header` request parameter `Idempotency-Key`
- `POST /notifications/read`: added the non-success response with the status `409`
- `POST /notifications/read`: added the non-success response with the status `422`
- `POST /notifications/{notificationId}/read`: added the new optional `header` request parameter `Idempotency-Key`
- `POST /notifications/{notificationId}/read`: added the non-success response with the status `409`
- `POST /notifications/{notificationId}/read`: added the non-success response with the status `422`
- `GET /oauth-clients`: endpoint added
- `POST /oauth-clients`: endpoint added
- `DELETE /oauth-clients/{clientId}`: endpoint added
- `PATCH /oauth-clients/{clientId}`: endpoint added
- `POST /oauth-requests`: endpoint added
- `GET /oauth-requests/{requestId}`: endpoint added
- `POST /oauth-requests/{requestId}/approval`: endpoint added
- `POST /oauth-requests/{requestId}/refusal`: endpoint added
- `GET /owner-access-requests`: endpoint added
- `POST /owner-access-requests`: endpoint added
- `GET /owner-access-requests/{requestId}`: endpoint added
- `POST /owner-access-requests/{requestId}/decision`: endpoint added
- `POST /presence/activity`: added the new optional `header` request parameter `Idempotency-Key`
- `POST /presence/activity`: added the non-success response with the status `409`
- `POST /presence/activity`: added the non-success response with the status `422`
- `POST /registration`: added the optional property `emailConfirmed` to the response with the `201` status
- `POST /reminders`: added the new optional `header` request parameter `Idempotency-Key`
- `POST /reminders`: added the non-success response with the status `403`
- `POST /reminders`: added the non-success response with the status `409`
- `POST /reminders`: added the non-success response with the status `410`
- `POST /reminders`: added the non-success response with the status `422`
- `POST /scheduled-messages`: added the new optional `header` request parameter `Idempotency-Key`
- `POST /scheduled-messages`: added the non-success response with the status `403`
- `POST /scheduled-messages`: added the non-success response with the status `409`
- `POST /scheduled-messages`: added the non-success response with the status `410`
- `POST /scheduled-messages`: added the non-success response with the status `422`
- `POST /scim/connections/{providerId}/adoptions`: added the optional property `emailConfirmed` to the response with the `200` status
- `POST /service-accounts`: added the new optional request property `personal`
- `POST /service-accounts`: the request property `role` became optional
- `POST /service-accounts`: added the optional property `emailConfirmed` to the response with the `201` status
- `GET /service-accounts/{userId}/api-keys`: added the optional property `items/items/client` to the response with the `200` status
- `POST /service-accounts/{userId}/api-keys`: added the optional property `key/client` to the response with the `201` status
- `DELETE /service-accounts/{userId}/api-keys/{keyId}/owner-access`: endpoint added
- `DELETE /service-accounts/{userId}/webhook`: endpoint added
- `GET /service-accounts/{userId}/webhook`: endpoint added
- `PUT /service-accounts/{userId}/webhook`: endpoint added
- `GET /service-accounts/{userId}/webhook/deliveries`: endpoint added
- `POST /service-accounts/{userId}/webhook/secret`: endpoint added
- `GET /sign-on/rules/effect`: added the required property `unlinkedMembers` to the response with the `200` status
- `POST /skill-proposals/{proposalId}/rejection`: added the new optional `header` request parameter `Idempotency-Key`
- `POST /skill-proposals/{proposalId}/rejection`: added the non-success response with the status `409`
- `POST /skill-proposals/{proposalId}/rejection`: added the non-success response with the status `422`
- `POST /threads/read`: added the new optional `header` request parameter `Idempotency-Key`
- `POST /threads/read`: added the non-success response with the status `409`
- `POST /threads/read`: added the non-success response with the status `422`
- `GET /users`: added the optional property `items/items/emailConfirmed` to the response with the `200` status
- `POST /users/{userId}/disable`: added the optional property `emailConfirmed` to the response with the `200` status
- `POST /users/{userId}/enable`: added the optional property `emailConfirmed` to the response with the `200` status
- `PATCH /users/{userId}/guest`: added the optional property `emailConfirmed` to the response with the `200` status
- `GET /users/{userId}/profile`: added the required property `directable` to the response with the `200` status
- `PATCH /users/{userId}/profile`: added the required property `directable` to the response with the `200` status
- `PUT /users/{userId}/role`: added the optional property `emailConfirmed` to the response with the `200` status
- `PATCH /webhooks/{webhookId}`: added the optional property `pausedAt` to the response with the `200` status
- `POST /webhooks/{webhookId}/resume`: endpoint added
- `POST /webhooks/{webhookId}/secret`: added the optional property `webhook/pausedAt` to the response with the `200` status
- `GET /workspace/settings`: added the required property `mcpOAuth` to the response with the `200` status
- `GET /workspace/settings`: added the required property `mcpOAuthHosts` to the response with the `200` status
- `GET /workspace/settings`: added the required property `mcpOwnerReading` to the response with the `200` status
- `GET /workspace/settings`: added the required property `serviceAccountCreation` to the response with the `200` status
- `PATCH /workspace/settings`: added the new optional request property `mcpOAuth`
- `PATCH /workspace/settings`: added the new optional request property `mcpOAuthHosts`
- `PATCH /workspace/settings`: added the new optional request property `mcpOwnerReading`
- `PATCH /workspace/settings`: added the new optional request property `serviceAccountCreation`
- `PATCH /workspace/settings`: added the required property `mcpOAuth` to the response with the `200` status
- `PATCH /workspace/settings`: added the required property `mcpOAuthHosts` to the response with the `200` status
- `PATCH /workspace/settings`: added the required property `mcpOwnerReading` to the response with the `200` status
- `PATCH /workspace/settings`: added the required property `serviceAccountCreation` to the response with the `200` status
- `GET /workspace/switches`: endpoint added
- `PUT /workspace/switches/{name}`: endpoint added
- `GET /a2a/agent-card`: endpoint added
- `GET /a2a/skills/converse`: endpoint added
- `POST /endpoints/assistant/internal/assistant-tools/trust-uses`: endpoint added
- `POST /endpoints/identity/oauth/register`: endpoint added
- `POST /endpoints/identity/oauth/revoke`: endpoint added
- `POST /endpoints/identity/oauth/token`: endpoint added
- `POST /mcp/tools/answer_form`: endpoint added
- `POST /mcp/tools/calendar_create_event`: endpoint added
- `POST /mcp/tools/calendar_delete_event`: endpoint added
- `POST /mcp/tools/calendar_events`: endpoint added
- `POST /mcp/tools/calendar_free_busy`: endpoint added
- `POST /mcp/tools/calendar_update_event`: endpoint added
- `POST /mcp/tools/call_api`: endpoint added
- `POST /mcp/tools/catch_up`: endpoint added
- `POST /mcp/tools/delete_message`: endpoint added
- `POST /mcp/tools/describe_api`: endpoint added
- `POST /mcp/tools/docs_edit`: endpoint added
- `POST /mcp/tools/docs_read`: endpoint added
- `POST /mcp/tools/drive_create_file`: endpoint added
- `POST /mcp/tools/drive_read`: endpoint added
- `POST /mcp/tools/drive_search`: endpoint added
- `POST /mcp/tools/drive_update_file`: endpoint added
- `POST /mcp/tools/edit_message`: endpoint added
- `POST /mcp/tools/find_channel`: endpoint added
- `POST /mcp/tools/find_person`: endpoint added
- `POST /mcp/tools/get_file`: endpoint added
- `POST /mcp/tools/list_my_channels`: endpoint added
- `POST /mcp/tools/my_mail_attachment`: endpoint added
- `POST /mcp/tools/my_mail_draft`: endpoint added
- `POST /mcp/tools/my_mail_modify`: endpoint added
- `POST /mcp/tools/my_mail_read`: endpoint added
- `POST /mcp/tools/my_mail_search`: endpoint added
- `POST /mcp/tools/my_mail_send`: endpoint added
- `POST /mcp/tools/my_mail_thread`: endpoint added
- `POST /mcp/tools/pin_message`: endpoint added
- `POST /mcp/tools/propose_entries`: endpoint added
- `POST /mcp/tools/propose_message`: endpoint added
- `POST /mcp/tools/react`: endpoint added
- `POST /mcp/tools/read_conversation`: endpoint added
- `POST /mcp/tools/read_record`: endpoint added
- `POST /mcp/tools/read_thread`: endpoint added
- `POST /mcp/tools/remind_me`: endpoint added
- `POST /mcp/tools/save_message`: endpoint added
- `POST /mcp/tools/schedule_message`: endpoint added
- `POST /mcp/tools/search_handbook`: endpoint added
- `POST /mcp/tools/search_messages`: endpoint added
- `POST /mcp/tools/search_workspace`: endpoint added
- `POST /mcp/tools/send_message`: endpoint added
- `POST /mcp/tools/set_status`: endpoint added
- `POST /mcp/tools/sheets_edit`: endpoint added
- `POST /mcp/tools/sheets_read`: endpoint added
- `POST /mcp/tools/slides_edit`: endpoint added
- `POST /mcp/tools/slides_read`: endpoint added
- `POST /mcp/tools/start_call`: endpoint added
- `POST /mcp/tools/upload_file`: endpoint added
- `POST /outgoing/accountReached`: endpoint added

## [0.2.1] - 2026-12-10

### Upgrade

- From 0.2.0 the api and the work role keep running; the release has
  no migrations. On Compose, `deploy.sh release v0.2.1` does the rest.
  On Kubernetes, when the api's image is pinned by digest alone, as
  OPERATIONS installs it, state the running release for this first
  upgrade:
  `RUNNING=v0.2.0 deploy/kubernetes/deploy.sh <overlay> v0.2.1`.
  Without it the script cannot tell the release and stops api
  and work first, which an overlay without the Job backup refuses
  unless `BACKUP_TAKEN=yes` is set.
- On Kubernetes with a secret store, delete the Redis exporter's old
  secret after the deploy; nothing uses it any more, and it would keep a
  second copy of the password in the cluster:
  `kubectl -n aiyori delete externalsecret redis-exporter-password` (its
  Secret goes with it). With plain Secrets, run
  `deploy/kubernetes/secrets.sh <dir> <namespace>` before the deploy, so
  the exporter finds its new Secret `redis-exporter-passwords`, and
  delete the Secret `redis-exporter-password` after it. On Compose,
  nothing to do.
- On Kubernetes, the sandboxes' admission reads its values from each
  sandbox namespace now; delete the ConfigMap nothing reads any more:
  `kubectl -n aiyori-sandbox-system delete configmap sandbox-policy`.

### Added

- **Upgrades without a person.** Each release states in
  `deploy/upgrade.env`, inside its signed bundle, the oldest release it
  upgrades from (`FROM`) and the last one whose upgrade stops api and
  work first (`STOP`). On Compose, `deploy.sh release` reads it, refuses
  a host older than `FROM`, stops the roles when needed, backs up,
  migrates, re-wraps keys, checks the audit chain and rolls back by
  itself when a step fails. On Kubernetes,
  `deploy/kubernetes/deploy.sh <overlay> vX.Y.Z` runs the same steps as
  Jobs. It finds the release a
  namespace runs in its record; for one deployed before, in its api's
  image tag or in `RUNNING`.
- **The first admin from configuration.** `aiyori invite -once -role
  admin` invites only while the workspace has no admin, so a deploy can
  run it every time. A Compose host invites `FIRST_ADMIN_EMAIL` on
  `deploy.sh install`.
- **Many instances on one platform** (ADR 0034, OPERATIONS.md, "Many
  instances on one platform"):
  - `aiyori provision` creates an instance's database and logins on a
    shared PostgreSQL cluster as an administrator with CREATEDB and
    CREATEROLE, without a superuser at run time; `-platform` prepares
    the cluster once, `-rotate-admin` rotates its administrator.
  - The Kubernetes overlay `overlays/instance` runs one instance on such
    a platform: its own namespace, keys, Redis and database, logins with
    the platform's database certificates only, and the first admin's
    invitation by mail.
  - A new instance starts small: 310m CPU and 712 MiB requested, one
    replica of each role (`components/instance-small`).
  - One platform Prometheus watches every instance; only it reaches the
    metrics ports, with a certificate of the platform's monitoring CA.
  - Compose and the single-instance Kubernetes overlays are unchanged.

### Fixed

- The Redis exporter of 0.2.0 failed at every start, so Redis was not
  measured and the alert ExporterDown fired; it reads its password
  again. The smoke test of a deploy now fails when Prometheus cannot
  scrape a target.

### Deprecated

- `nextCursor` in the request of `setChannelPosters`
  (`PUT /channels/{channelId}/posters`) is deprecated; the operation
  ignores it. It goes in the next minor release.

### API changes

- `PUT /channels/{channelId}/posters`: request property `nextCursor` deprecated

## [0.2.0] - 2026-12-09

### API changes

For clients of the 0.1 API (REST and MCP's `call_api`):

- **Breaking:** `GET /sign-on/emergency-accounts` (listEmergencyAccounts)
  answers `{items, nextCursor}` instead of `{userIds}`; read `items`.
  `PUT` keeps `userIds`.
- **Breaking:** in the answer of createInvites, `invite.link` is absent
  when the link went by mail (a recovery of an existing account, or a row
  with `mail` on a server that sends mail, not a guest's). The new required
  `invite.mailed` says so: when it is true, the person gets the link at
  their own address; do not wait for a link to hand on.
- These operations now need a browser session signed in within the last
  10 minutes, and answer 403 with problem type `sign-in-again` otherwise:
  createMyApiKey, createServiceAccountApiKey, setUserRole, createInvites
  for an admin or compliance account, setEmergencyAccounts, linkSignOn,
  createSignOnProvider, updateSignOnProvider, updateSignOnRules, and
  SCIM's createScimConnection, rotateScimToken and adoptScimAccount. Sign
  in again and repeat the request; with single sign-on, start it with
  `fresh` (`POST /sign-on/providers/{id}/start`), so the provider asks
  for the sign-in again instead of reusing its own session.
- Every list answers `items` and `nextCursor`. A list that answers in one
  page leaves `nextCursor` absent; a client that follows it pages every
  list alike.
- Posting a message (postMessage) and an incoming webhook take an
  `Idempotency-Key`: a retry with the same key, caller and body within 24
  hours gets the first answer instead of doing the work again. Once the
  message is edited, the retry gets 410 `message-edited`; once it is
  deleted or retention removed it, 410 `message-deleted`. Both name the
  message in `messageId` and hold none of its text. The message was
  posted: do not send it again, not even with a new key. A key still
  being answered gets 409 `idempotency-key-in-flight`: retry later. A key
  reused within 24 hours with a different body gets 422
  `idempotency-key-reused`: use a new key.
- A problem's `type` names the kind of error with a stable URI
  (handbook, reference/problems) instead of `about:blank`, its `title` is
  the type's, and `instance` is the request id. Decide by the type; treat
  one you do not know by its status.
- Every operation documents 429. A 429 of the request limits carries
  `RateLimit-Policy` and `RateLimit` beside `Retry-After`.
- Clients tolerate values of response enums they do not know; new
  releases add values without a new minor.

### Upgrade

Only from 0.1.35, in this order:

1. Run 0.1.35 first, for a while, so the open apps and tabs load it.
2. Check that Administration → Google Workspace shows Google's OAuth
   client, or that the log of 0.1.35's api says "moved Google's OAuth
   client to the connectors module". Otherwise enter the client there
   before the deploy: meetings migration 00011 removes the old copy, and
   Google's sign-ins and meetings stop until an admin enters it again.
3. Stop the api and the work role before the deploy:
   `$COMPOSE stop api work` on Compose, or scale both to 0 on Kubernetes
   (`kubectl -n aiyori scale deploy/api deploy/work --replicas=0`). The
   schema contractions (connectors, meetings, notify, chat, integrations
   and assistant drop columns, tables and values, most of which 0.1.35
   still reads) and the re-wrap of the stored secrets and tokens
   (`rekey`) need them stopped; the deploy starts them again. On Compose,
   `deploy.sh release` takes the backup. On Kubernetes, once both are at
   0, take it yourself: a `pg_dump` of the database `aiyori` as
   `backup.sh` makes it, or note the time for the server's point-in-time
   recovery; and check that the store holds the keys
   (deploy/OPERATIONS.md, Kubernetes, "Backup and restore").
4. On Kubernetes, before the deploy:
   - add to the secret store `aiyori/secrets_keks_older` and
     `aiyori/ai_keys_keks_older`, empty or `none`, and
     `aiyori/redis_exporter_password`, a new random value;
   - on the external Redis, add the user `redis-exporter` with that
     password's hash, as in `redis_users_acl` (`secrets.sh`): only
     `+ping +info +latency|latest`, no key and no channel;
   - on the external PostgreSQL, run the new `init.sql` again (it adds
     the login `aiyori_monitor` with `pg_monitor`) and add the line
     `workloads   postgres-exporter  aiyori_monitor` to `pg_ident.conf`,
     then reload it;
   - optionally set `ALERT_MAIL_TO` (where Alertmanager mails alerts) and
     `SECURITY_CONTACT` (`security.txt`) in the overlay's settings.

   On Compose, `deploy.sh release` does all of this: `secrets.sh`
   creates the new secrets and the Redis user, and `init.sql` runs again
   for the login. Set `ALERT_MAIL_TO` and `SECURITY_CONTACT` in `.env`
   if you want them.
5. Going back to 0.1.35: do not use `deploy.sh rollback` alone, even when
   0.1.35's script suggests it after a failed deploy. Once a contraction
   or `rekey` has run, 0.1.35 can neither use the schema nor open the
   re-wrapped secrets. Restore the database and the keys from the backup
   of step 3 (deploy/OPERATIONS.md, "Backup and restore"); what happened
   since is lost.

After the upgrade:

- Open tabs and installed apps must reload once; a dialog asks for it.
- Every account from before 0.2.0 counts as unconfirmed. An admin
  recovers a member in the app only once that person has redeemed a link
  that came by mail, and only on a server that sends mail. The operator
  recovers every other account (admins, compliance accounts, guests,
  accounts an identity provider manages, and every account until its
  address is confirmed), with the account's current role (`member`,
  `admin`, `compliance` or `guest`; a guest keeps its end and channels):
  `$COMPOSE run --rm --no-deps -T api invite -email <address> -role member`
  on Compose, or
  `kubectl -n aiyori exec deploy/api -- /aiyori invite -email <address> -role member`
  on Kubernetes. Send the printed link to the person's own address.
- Every session from before the upgrade counts as an old sign-in, so
  admins sign in again before the operations that now need a recent one
  (see API changes).

### Added

- **Accounts:** no admin can take over an account. An invitation to an
  address that has an account goes by mail to that address, and
  invitations from the app go by mail when the server sends mail, except
  a guest's. An admin no longer recovers an admin, a compliance account,
  a guest or an account an identity provider manages; the operator does,
  with `aiyori invite`. Each person is told by mail of a new passkey, API
  key or sign-on link on their account; a notice that still fails after 5
  attempts is in the audit log as `account_mail.failed`. Changes that
  grant access need a sign-in within the last 10 minutes; the app asks to
  sign in again, and with single sign-on the provider asks too.
- **Link previews:** a channel's owners and admins can turn off previews
  of new links in the channel (its details, About → Link previews; API
  `updateChannel`, `linkPreviews`), and each person can turn off previews
  of the links they post (Settings → Preferences → Previews of my new
  links; API `updateMyPreferences`, `previewMyLinks`). "Show link
  previews" still hides previews for that person alone. Previews already
  shown stay when a switch is turned off, and turning one on again
  fetches nothing for older links. A message posted or edited while a
  switch was off never gets previews, not even for a link added by a
  later edit. The workspace switch under Administration → Workspace works
  the same way.
- **Shared channels:** the copy of a message in a partner organization
  gets no previews there when the workspace, the channel or its author had
  them off here, and never for an assistant's answer; the partner must run
  0.2.0 or later. Workspaces on different releases keep sharing a
  channel, and the channel's sharing settings show what waits for the
  partner to update.
- **Images:** an uploaded image gets a thumbnail, which the feed shows
  instead of the original.
- **Signing out** forgets the person's recent emoji, picker tab and time
  zone answer in that browser.
- **Errors in the browser:** a crash in a signed-in browser reaches the
  operators (a metric, a log line and the alert ClientErrors). A server
  that hangs shows an error after 35 seconds, and a message sent offline
  says that it waits. An error notice shows the request id in its
  technical details, to pass on to the operator.
- **Encryption:** a device keeps its keys under storage pressure, and one
  whose store vanished offers to restore them.
- **Operations:**
  - `secrets_kek` and `ai_keys_kek` can be rotated without losing what
    they protect (`rekey`).
  - Alerts reach the operator by mail (`ALERT_MAIL_TO`), each with what to
    do, and new exporters watch PostgreSQL and Redis.
  - A new server is installed from a signed release, without a git
    checkout. Only the latest release gets fixes, and a host upgrades
    through every minor. The floor is 8 CPUs and 8 GiB for up to 1,000
    people online. The images carry `THIRD_PARTY_LICENSES`.
  - Hosts can archive PostgreSQL's WAL and turn on traces.
  - A deploy lets running jobs finish and resumes the AI answers it cut
    off.
  - `security.txt` names the operator's contact (`SECURITY_CONTACT`).
- **Webhooks and other deliveries** spread their retries, wait as long as
  a receiver asks, and pause only the receiver that is down, for at most a
  day.

### Changed

- **The app loads faster:** the first load carries the shell and one
  language, 479 kB instead of 856 kB gzipped.
- **Security headers:** no other site can embed or load Aiyori, and API
  answers are not cached.
- **At a desk,** a page opened from the sidebar puts the focus on its
  heading.
- **Editing a message** while link previews are off keeps the previews it
  has; it used to remove them.

### Fixed

- A link to a message far back reaches it even when the list refreshes
  meanwhile.
- Settings → AI → Skill proposals shows the section heading "AI" again.
- An AI rule's end shows in the person's language and time zone, and the
  download of an encrypted file is no longer cut short.
- A value the app does not know yet shows as it is, not as nothing.
- An instance that lost PostgreSQL reports not ready until it reconnects.
- A backup no longer fills the disk with a second copy of the attachments
  in Docker's log, and every container keeps at most 50 MB of logs.

### API changes in detail

oasdiff's list of the changes to the REST contract since 0.1.35, except
those every operation has: each documents 429 with its rate-limit
headers, and each list answers an optional `nextCursor`.

- **Breaking:** `POST /invites`: the response property `items/items/invite/link` became optional for the status `200`
- **Breaking:** `GET /sign-on/emergency-accounts`: removed the required property `userIds` from the response with the `200` status
- **Warning:** `GET /audit-events`: added the new `account_mail.failed` enum value to the `items/items/action` response property for the response status `200`
- **Warning:** `GET /audit-events/export`: added the new `account_mail.failed` enum value to the `items/action` response property for the response status `200`
- **Warning:** `GET /me/export`: added the new `account_mail.failed` enum value to the `auditEvents/items/action` response property for the response status `200`
- `GET /attachments/{attachmentId}/thumbnail`: endpoint added
- `GET /audit-events`: added the new enum value `account_mail.failed` to the `query` request parameter `action`
- `GET /audit-events/export`: added the new enum value `account_mail.failed` to the `query` request parameter `action`
- `GET /channel-directory`: added the required property `items/items/linkPreviews` to the response with the `200` status
- `GET /channel-shares`: added the required property `items/items/waitingDeliveries` to the response with the `200` status
- `GET /channels`: added the required property `items/items/linkPreviews` to the response with the `200` status
- `POST /channels`: added the required property `linkPreviews` to the response with the `201` status
- `GET /channels/by-id`: added the required property `items/items/linkPreviews` to the response with the `200` status
- `GET /channels/{channelId}`: added the required property `linkPreviews` to the response with the `200` status
- `PATCH /channels/{channelId}`: added the new optional request property `linkPreviews`
- `PATCH /channels/{channelId}`: added the required property `linkPreviews` to the response with the `200` status
- `POST /channels/{channelId}/attachments`: added the optional property `thumbnail` to the response with the `201` status
- `GET /channels/{channelId}/files`: added the optional property `items/items/attachment/thumbnail` to the response with the `200` status
- `POST /channels/{channelId}/join`: added the required property `linkPreviews` to the response with the `200` status
- `GET /channels/{channelId}/messages`: added the optional property `items/items/attachments/items/thumbnail` to the response with the `200` status
- `POST /channels/{channelId}/messages`: added the new optional `header` request parameter `Idempotency-Key`
- `POST /channels/{channelId}/messages`: added the non-success response with the status `409`
- `POST /channels/{channelId}/messages`: added the non-success response with the status `410`
- `POST /channels/{channelId}/messages`: added the non-success response with the status `422`
- `POST /channels/{channelId}/messages`: added the optional property `attachments/items/thumbnail` to the response with the `201` status
- `GET /channels/{channelId}/pins`: added the optional property `items/items/message/attachments/items/thumbnail` to the response with the `200` status
- `PUT /channels/{channelId}/posters`: added the new optional request property `nextCursor`
- `GET /channels/{channelId}/share`: added the required property `share/waitingDeliveries` to the response with the `200` status
- `POST /channels/{channelId}/share`: added the required property `share/waitingDeliveries` to the response with the `201` status
- `POST /channels/{channelId}/share/accept`: added the required property `waitingDeliveries` to the response with the `201` status
- `POST /client-errors`: endpoint added
- `POST /connector-apps`: added the optional property `instance` to the response with the `422` status
- `POST /connector-connections/sign-in`: added the optional property `instance` to the response with the `422` status
- `POST /connector-connections/sign-in/finish`: added the optional property `instance` to the response with the `422` status
- `POST /direct-channels`: added the required property `linkPreviews` to the response with the `200` status
- `POST /invites`: added the new optional request property `items/items/mail`
- `POST /invites`: added the required property `items/items/invite/mailed` to the response with the `200` status
- `GET /me/export`: added the required property `preferences/previewMyLinks` to the response with the `200` status
- `GET /me/preferences`: added the required property `previewMyLinks` to the response with the `200` status
- `PATCH /me/preferences`: added the new optional request property `previewMyLinks`
- `PATCH /me/preferences`: added the required property `previewMyLinks` to the response with the `200` status
- `GET /messages`: added the optional property `items/items/attachments/items/thumbnail` to the response with the `200` status
- `GET /messages/{messageId}`: added the optional property `attachments/items/thumbnail` to the response with the `200` status
- `PATCH /messages/{messageId}`: added the optional property `attachments/items/thumbnail` to the response with the `200` status
- `POST /messages/{messageId}/answers`: added the optional property `attachments/items/thumbnail` to the response with the `201` status
- `PATCH /messages/{messageId}/interaction`: added the optional property `attachments/items/thumbnail` to the response with the `200` status
- `POST /messages/{messageId}/interaction/answers`: added the optional property `attachments/items/thumbnail` to the response with the `200` status
- `POST /messages/{messageId}/quotes`: added the optional property `attachments/items/thumbnail` to the response with the `201` status
- `GET /messages/{messageId}/replies`: added the optional property `items/items/attachments/items/thumbnail` to the response with the `200` status
- `GET /saved-messages`: added the optional property `items/items/message/attachments/items/thumbnail` to the response with the `200` status
- `GET /search/messages`: added the optional property `items/items/message/attachments/items/thumbnail` to the response with the `200` status
- `GET /search/messages`: added the required property `channels/items/linkPreviews` to the response with the `200` status
- `GET /search/workspace`: added the optional property `items/items/message/attachments/items/thumbnail` to the response with the `200` status
- `GET /search/workspace`: added the required property `channels/items/linkPreviews` to the response with the `200` status
- `GET /sign-on/emergency-accounts`: added the required property `items` to the response with the `200` status
- `POST /sign-on/providers/{providerId}/start`: added the new optional request property `fresh`
- `POST /skill-proposals/{proposalId}/acceptance`: added the optional property `instance` to the response with the `422` status
- `POST /skills`: added the optional property `instance` to the response with the `422` status
- `PUT /skills/{skillId}/files`: added the optional property `instance` to the response with the `422` status
- `GET /threads`: added the optional property `items/items/root/attachments/items/thumbnail` to the response with the `200` status
- `GET /users/{userId}/shared-channels`: added the required property `items/items/linkPreviews` to the response with the `200` status

## [0.1.35] - 2026-12-08

### Upgrade

- An installed app or open tab still on 0.1.34 or older can take two
  reloads, or two starts of the installed app, before it shows 0.1.35:
  the old version answers the first one while the new one installs.
- Run 0.1.35 for a while before upgrading to 0.2.0, so the open apps
  load it: only pages on 0.1.35 or newer are required to reload when
  the server moves to a new minor version.

### Fixed

- **web:** a part of the page that fails no longer takes down the whole
  app. It shows what failed and a Reload button, while the sidebar,
  navigation and the update notice keep working. 0.1.34 crashed in an
  app still running 0.1.33, at "evaluating 'e.reminders.map'".
- **web:** Reload and a restart of the installed app always load the
  current release; a new release takes over at once instead of waiting.
  Open pages keep the previous release's files, and a page never
  reloads by itself while text is typed in it.

### Added

- **web:** when the server runs a release the page cannot work with (a
  new minor version), a dialog requires the reload and cannot be put
  off. If the new version is not available yet during a deploy, it says
  so instead of reloading in circles.
- **release:** a release that breaks the API must be a new minor
  version; `make lint` and the release scripts check the contract
  against the last release (ADR 0033), and the notes list API changes.
