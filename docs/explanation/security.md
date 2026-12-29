# Security

What Aiyori protects and how, for an auditor or an admin who decides
whether to run it. Each section names the ISO/IEC 27001:2022 Annex A
controls it covers and links to the ADR with the details. Attackers and
boundaries: [Threat model](./threat-model.md). Reporting a vulnerability:
`SECURITY.md`. Running a host: [Operations](../../deploy/OPERATIONS.md).

## Sign-in and accounts

Annex A 5.16, 5.17, 5.18, 8.2, 8.5. Code: `internal/identity`.

- **No passwords**: a passkey bound to the host name, or OpenID Connect
  or SAML 2.0 sign-on ([ADR 0008](../adr/0008-passkeys-and-server-side-sessions.md),
  [Single sign-on](../explanation/sign-on.md)). With SSO only, passkeys
  remain for one or two emergency admins and for guests.
- **Accounts** come from a one-time invitation, a sign-on provider for
  its verified domains (off by default), or SCIM with the connection's
  own token ([Provisioning over SCIM](../explanation/provisioning.md)). A provider account
  is never linked to an existing account by address, except that the
  first sign-on of an address claims a member account an import marked
  as claimable and nobody signed in to yet (`users.claimable`). An
  account that lost its ways in later (passkeys removed by "SSO only",
  links with a deleted provider) is recovered by an invitation (Recovery
  below), never by its address.
  Any other sign-on whose vouched address an account holds is refused
  (audited as a failed sign-in) and mailed to every admin, at most once
  a day per address, who decides: the account may be the person's, or
  one a member registered with an invitation link they were handed for a
  colleague's address. The directory shows every address nobody
  confirmed (`emailConfirmed`).
  SCIM never links an admin's or compliance account to a subject, not
  by an admin's adoption either; moving any other account's link ends
  its sessions and keys.
- **Sessions** are server-side and hashed, last 30 days or 7 idle days,
  and are revocable. A new sign-in in a browser ends the session it
  held; a provider's back-channel logout ends the sessions it started.
- **Disabling** an account ends its sessions and API keys, stops its
  passkeys at once and its realtime connections at the next token
  refresh. Enabling restores none of them.
- **Roles**: `admin`, `member`, `guest` ([Guests](../explanation/guests.md)),
  `compliance` ([Legal holds and eDiscovery](../explanation/legal-holds.md)).
  Nobody changes their own role; the last admin cannot be removed,
  demoted or disabled. Members invite only as members, only if
  allowed and at most 100 people a day, and a refused invitation reveals
  no account.
- **Only a browser session** creates or restores access (keys,
  invitations, sessions, enabling an account, an assistant's
  always-allow rule), so a leaked API key cannot outlive its revocation
  ([ADR 0009](../adr/0009-api-keys-and-scopes.md)).
- **Recovery** is an invitation that adds a passkey to an existing
  account. Under SSO only it adds a passkey only to an emergency account
  or a guest; anyone else accepts it by signing in through a provider,
  which links that provider account and adds no passkey. A recovery, and
  under SSO only every invitation, links a provider account only when
  the provider vouches for exactly the invited address, verified as its
  kind requires. That ties the link to the member's own verified address
  and stops a link to another identity or by accident. It does not stop
  a provider an admin runs: a provider is trusted with the accounts it
  links, so members accept a recovery only through their organization's
  provider. Besides a guest's and the operator's invitations, an admin's
  recovery of a member is the only one SSO only lets through. An admin's
  recovery link goes only by mail and is never shown to the admin, and
  an admin recovers only a member whose address is confirmed
  (`email_confirmed_at`: set only by redeeming a mailed link, cleared
  when a provider changes the address). Every other account, admins and
  compliance accounts included, and every account while no mail is
  sent, is recovered by the operator (`aiyori invite`).
- **New credentials are announced**: a new passkey, API key or sign-on
  link, and a replaced address, are mailed to the account's (old)
  address. The notice is written in the change's transaction and sent
  with retries; a final failure is audited (`account_mail.failed`).
- **Recent sign-in**: creating an API key, changing a role, inviting an
  admin or compliance account, changing emergency accounts, linking a
  sign-on, changing sign-on or SCIM, and deleting one's own account need
  a sign-in within 10 minutes (`sessions.authenticated_at`). A passkey
  proves it; a single sign-on only when the provider authenticated the
  person again (`prompt=login` and `auth_time`, SAML `ForceAuthn` and
  `AuthnInstant`). A stale session is not signed out: the web app asks
  the person to confirm who they are in place. With a passkey it runs a
  confirming sign-in (`beginLogin` with `confirm`), bound to the person
  and the session it confirms. It offers and accepts only that person's
  passkeys, so another person's passkey in the same browser cannot take
  the session over. The fresh session replaces the confirmed one in one
  transaction, which rolls back when that session has ended meanwhile, so
  a confirmation never starts a session of its own. A refusal is audited
  as a failed sign-in naming the person. The change is then sent again.
  With single sign-on it starts a fresh sign-on that returns to the same
  page, where the person repeats the change.

## API keys and agents

Annex A 5.15, 5.17, 8.5. Details: [ADR 0009](../adr/0009-api-keys-and-scopes.md),
[Agent tools and sandbox](../explanation/agent-tools.md),
[OAuth for MCP clients](../explanation/mcp-oauth.md).

- A key is hashed, valid at most a year, revocable, scoped per API tag
  (`internal/identity/scopes.go`) and never exceeds its account. Admin
  rights need admin scopes per area (`<tag>:admin-read`,
  `<tag>:admin-write`), which only an admin's key carries.
- A key limited to channels reaches 1 to 50 channels fixed at creation,
  and only the operations marked for it.
- MCP, A2A and AG-UI take only API keys, MCP also a connection's access
  token; each step is the API operation itself.
- **Connected MCP tools** (OAuth 2.1, [OAuth for MCP clients](../explanation/mcp-oauth.md), MCP 2026-07-28). Aiyori
  is its own authorization server for `/api/v1/mcp` and accepts no
  other server's token; the protocol is rho-kit's
  `auth/oauth2/server`, consent, grants, scopes and audit are Aiyori's.
  A connection is a grant: a key of the person's own external agent
  with the client named, so every key rule holds (scopes, channels, end
  date of at most a year, revocation, disabling). Consent needs a
  browser session with a recent sign-in and never grants admin scopes,
  `assistant-confirmation:write` or SCIM; scopes only grow by a new
  consent. PKCE (S256) is required, redirect URIs match exactly and are
  https, http on loopback with any port, or a private-use scheme, and
  every authorization answer carries `iss` (RFC 9207). Tokens are
  opaque and hashed: an access token lasts an hour, is bound to the MCP
  endpoint and refused by REST, A2A, AG-UI and the realtime socket, which
  signs no token for it (not through `call_api` either) and admits no
  connection naming a grant; a refresh token rotates and names its
  grant's secret family, kept in one record per grant: the previous token
  within a minute gets the same answer (sealed with a key only that
  refresh token gives), and any other token of the family at any age, or
  a code's second use, ends the grant; an unknown family ends nothing.
- **Which client.** A client is a Client ID Metadata Document fetched
  through the egress guard without redirects, registered in advance by
  an admin, or registered dynamically (deprecated, capped per address
  and in all, deleted after a day unless granted). Consent shows the
  host the server proved, never trusting the name, and warns that
  Aiyori cannot confirm the app unless the client was registered in
  advance or every redirect URI is https on its document's host. The
  workspace's `mcpOAuth` closes the flow: off (which also stops every
  grant's tokens), on, or hosts (only clients registered in advance and
  documents on listed hosts). Registering in advance needs an admin's
  browser session with a recent sign-in, is audited and mails every
  admin; an admin key may list and delete, and deleting ends the
  client's grants. A new connection, added scopes and a standing
  delegation are mailed to the person; the audit log names the proven
  host, never the client's name.
- **Reading for the owner.** A connected tool reads with its owner's
  memberships only on a call that sends the handle of the owner's yes
  (`Aiyori-Owner-Access`); without it, it reads as its own account. A
  yes is a request the owner decided (for an hour, or until the grant
  ends, which needs a recent sign-in like a new API key), or the
  owner's message to the tool: the tool asks with the message's id and
  the owner decides, unless they chose at consent that their message is
  the yes, which then holds for that one message until the tool answers
  or 15 minutes have passed. Each handle carries its own scopes and
  channels, within the grant's read scopes; never writing, never admin
  rights, and a teammate's message offers nothing.
  Each such call is audited as the tool, naming the owner and the
  handle. `mcpOwnerReading` off ends every delegation.
- Work a key starts (answers, commands, tasks, reminders, scheduled
  messages, scripts, imports) does only what the key may when it runs; a
  revoked key or disabled account stops what is queued.
- A **person's own external agent** (`@Grok` for their AI tool,
  `createAgent` with runtime `external` and owner `me`) is a member owned by them, shown
  as "Agent of" its owner; the workspace's `externalAgentCreation` allows
  it, at most 5 enabled and 25 in all each, never for guests. Only its
  owner issues its keys (chat only to start with), so it acts for nobody
  else's tool; an admin lists and revokes them and disables it. It is
  disabled with its owner; when the owner is erased it stays theirs,
  disabled, so no one issues it a key to read what people sent their
  tool. After a rollback to 0.2.1 an admin may issue such an account a
  key and an erasure makes it the organization's.
- **Limiting `externalAgentCreation` to admins later** stops what
  creates or redirects access for people who are no admins: a new
  account of their own, a new key for one, an OAuth consent, setting or
  rotating its webhook, and sending its proposals. What exists keeps
  working: their accounts stay enabled, their keys and OAuth grants
  keep acting (refreshing too), their webhooks keep delivering, and
  their tools keep proposing. To stop that as well, an admin disables
  each such account (**Administration → Agents**, or
  `disableUser`): its keys and grants end at once, its webhook sends
  nothing more, and its waiting proposals go within a round.
- **Trust boundaries of a person's external agent.** Anyone may open a
  direct conversation with it or mention it where it is a member: what
  they write reaches its owner's outside tool, which the badge names.
  Only its owner adds it to a channel and it creates none, so it is in
  no channel its owner is not, and it leaves a channel with its owner; a group conversation
  with it may leave its owner out, as a direct one does. It acts only
  with its own key, member role and memberships: nothing a teammate
  triggers through it runs with its owner's rights. Where it is no
  member it is asked only as an outside agent, below, and only where its
  owner is a member.
- **Agents asked where they are no member** (ADR 0040, module
  `invocations`). Every call of an agent is an invocation, written in
  the transaction that stores the message: agent, asker, conversation,
  trigger, hops, grant, runtime, the webhook's host, outcome and cost,
  never text. What an account is is derived, never set: a person; an
  agent, `hosted` (run in Aiyori) or `external` (a person's or the
  organization's, reached with its own keys); a workflow's account (a workflow's
  or an integration's); or a system account (a provisioning
  connection's or a meeting feed's, shown with its connection's name).
  Only an agent is listed among agents (`listAgents`) or offered for a
  mention. An external agent is **askable**, asked where it is no
  member, only with a webhook and its owner's opt-in to the invocation
  envelope (given from a browser session, ADR 0009); one that is not,
  and every workflow's and system account, whatever keys it holds, is
  never asked there and is reached as a member only. An outgoing
  webhook and a slash command are triggers on their integration's
  account: each firing is an invocation of it (trigger
  `outgoingWebhook` or `command`, the message's author or the caller as
  asker) with today's payload, never an envelope, limited in hops and
  not capped. Removing the
  webhook or the opt-out closes the agent's open invocations as
  `agentUnreachable` and ends their handles; every change of what an
  agent is is told to everyone signed in, so badges and mention lists
  follow.
- **One agent, the same checks** ([Agents](../explanation/agents.md), "One thing: the agent").
  `/agents` creates, reads, changes, disables and enables an agent of
  either runtime, and each step is the operation it replaced, with that
  operation's scope and rule: a hosted agent by the assistant module's
  (`assistant:read`/`assistant:write`), an external one by identity's
  external agents (`identity:read`/`identity:write`; created only from
  a browser session, disabled by its owner as their own or by an admin,
  enabled only by an admin). A key needs only that runtime's scope
  (`x-runtime-scopes`), no `agent:*` scope. What only one runtime has (a hosted agent's
  versions, evaluations and notes; an external one's keys, webhook and
  envelope) answers `wrongRuntime` (409) for the other runtime only to
  whoever manages that agent, and 404 to anyone else, so an id tells no
  one more than before.
  - **The grant** is what one invocation reads: ids only, the message,
    the thread or the conversation, each also with its documents ([Record, documents and polls](../explanation/documents-and-polls.md)). The default is
    the thread for an assistant and the message for an outside agent.
    It never reaches beyond what the asker reads, for a person's
    outside agent beyond what its owner reads (it is asked only where
    its owner is a member), and where a guest is a member beyond what
    the guest reads. An end-to-end encrypted conversation admits no
    agent that is no member, at any grant. Chat checks the grant of the
    one invocation (`chat.Access.Invocations`); an open answer is no
    proof.
  - **The read handle** is a token of one invocation, stored by its
    hash. An outside agent reads with it (the header
    `Aiyori-Invocation`, or the argument `handle` of the MCP tools
    `read_question` and `answer_question`) only
    together with a live key or OAuth grant of its own account, over
    REST or MCP, never beside `Aiyori-Owner-Access`, and reads only its
    grant whatever the key may read, in a public channel too; it writes
    only its reply. The agent's own key without the handle still reads
    public channels as every account but a guest does: the grant limits
    what the invocation reads, not what the agent may read anyway
    (`identity.Principal.ReadsPublic`). It lasts
    15 minutes from the envelope, or until the deadline of a workflow's
    step that asked (7 days at most), and ends at once when the reply closes
    or is stopped, the asker is disabled, erased or leaves, the mention
    is edited or deleted, the conversation's grant, yes or switch or the
    workspace's switch turns off, the agent is disabled, a key or grant
    of it is revoked, its owner changes or leaves, or `integrations` is
    switched off. A browser session never carries one. Each end has a
    unit test (`internal/modules/invocations/ends_test.go`,
    `handles_test.go`).
  - **Consent.** An admin turns mention without membership on for the
    workspace (off by default); each conversation's owners, or a direct
    or group conversation's people, can turn it off there. In a channel
    its owners set the grant per agent, which posts a system line and
    shows a banner above the messages. In a direct or group
    conversation every person says yes once per agent; until each has,
    a later member too, the grant stays at the asker's message, and a
    withdrawn yes ends that agent's open handles there. Only people
    decide, never an external agent. A guest is offered no agent that
    is no member and the server refuses one.
  - **Caps.** `AGENT_INVOCATIONS_PER_ASKER_PER_HOUR` and
    `AGENT_INVOCATIONS_PER_CHANNEL_PER_HOUR`, for every runtime, in the
    api and the work role alike; a delivery to a member and an
    integration's firing are not capped. A chain past 3 hops
    (`chat.MaxAgentDepth`) is refused, an outgoing webhook's firing and
    a slash command's call too: the delivery is skipped and the call
    refused. A refused invocation still posts
    the message; its reply closes as `agentUnreachable` (a module off, a
    chain too deep, an agent that cannot be reached) or `rateLimited`.
  - **Inside and outside.** What an outside agent received is beyond
    Aiyori's retention, erasure and legal hold; Aiyori keeps what it
    sent by id and the answer. Taint, confirmations and held answers
    ([Trust rules](../explanation/trust-rules.md)) exist only for assistants. The first use of an outside
    agent shows the asker a notice naming the host its webhook sends
    to, and again when that host changes; its badge names the runtime
    and says that every call is logged.
  - **Stopping agents.** `invocations` has no kill switch. The
    workspace's switch ends every outside agent's handle at once;
    switching off `integrations` ends them too and refuses new external
    invocations, switching off `assistant` refuses assistants in
    channels they are not in (`deploy/OPERATIONS.md`, Agents).
- **A message a person's external agent proposes** (`proposeMessage`)
  is kept for its owner alone (`users.owner_id` when it proposed), who
  sends it as the account, with an edit, or discards it; the account may
  read and take back its own but never send it. Sending posts with what
  the proposing key may do then and checks that the account is still
  owned by the sender, so a revoked key, a disabled account, a lost
  membership or a new owner stops it. The sender must also still be one
  who could issue the account a key (no guest, while the workspace's
  `externalAgentCreation` lets them create one) and must read the
  conversation it goes to, so an owner does not post their own words as
  the tool where they no longer are, such as someone's direct
  conversation with the tool. Its text comes from the tool and
  may carry instructions someone planted for it: the card says so. It
  waits at most 7 days, and goes when the account is disabled. A send is
  audited (`message_proposal.sent`, by the owner, with whether they
  edited the text). Only the owner sends it, but not only by hand: in
  the web app, or with any API key of their own with `chat:write` and
  `schedule:write` (AI first, ADR 0009). So the person's look at the text
  is not enforced: a script or another tool that holds such a key of the
  owner's sends the proposals of every account they own, unread. A tool
  connected through OAuth ([OAuth for MCP clients](../explanation/mcp-oauth.md)) cannot: its token is its own
  external agent's, never the owner's, and only the owner sends. It is
  in the owner's export and goes with the erasure of the owner or the
  account.
- A person's own workflow (ADR 0037, scope `person`) acts as that
  person, as identity authenticates them at each step, without the key
  that saved it, and only where they may act; it has no account of its
  own. Every message it posts carries the workflow's name as a mark
  (`chat.messages.automation`), which readers see and which starts no
  workflow, so it cannot pass for the person typing nor loop. Only that
  person reads, changes or lists it, admins neither, and a key limited to
  channels reaches none. Its definitions and runs are the person's
  personal data: in their export (ADR 0016) and deleted with their
  erasure. Deleting any workflow, and that erasure, keep the runs a legal
  hold covers ([Legal holds and eDiscovery](../explanation/legal-holds.md)): the workflow is gone for every reader, and the
  sweep deletes it with them once no hold covers them.
- A workflow an assistant writes is a draft for the person who asked,
  kept apart from the workflows, so nothing it names runs or is called:
  text an assistant read cannot set up a call by itself. The person sees
  each link, mention, target and connector input they did not write marked
  with where it was read,
  and enabling it is their own act, under their rights
  ([Workflows](../explanation/workflows.md#proposed-by-an-assistant)).
- A skill's script gets a read key for its channel only after the asking
  person says yes, without admin rights, ending with the run.
- A key approves an assistant's call only with
  `assistant-confirmation:write`, which no starting point of the key
  dialog includes and which the dialog warns about: with it, the agent
  holding the key approves its own assistant's calls ([Trust rules](../explanation/trust-rules.md)). A
  refusal or an answer needs only `assistant:write`. A confirmed write
  of a module tool runs only on a decision the api recorded for that
  call, once, and the api counts every call a trust rule lets run
  against the rule's hourly caps; the work role only reads that count.
  The judge a trust rule calls after the run read something stays in
  the work role, which alone knows what the run read, and so does every
  check on the work role's own tools (web, browser, sandbox,
  connectors), which it runs itself.
- **Rate limits**: 600 requests a minute per signed-in person, per key,
  and per client address (IPv4 or IPv6 /64) for anonymous requests.
  Failed credential lookups are capped per address without shutting out
  valid sessions behind it; sign-in ceremonies are capped per address
  and in all (`internal/app/limits/ratelimits.go`).

## Who sees what

Annex A 5.15, 8.3.

| Data                                                    | Who can read it                                                                                                                                                                                                             |
| ------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| A private channel                                       | its members; others get 404. Being admin opens none, also when the account that alone owned it is deleted: its longest-standing member takes it over, or it is archived.                                                    |
| Email addresses                                         | the person, admins, and others if the person shows it. A full address finds its account.                                                                                                                                    |
| Name, title, avatar, status, phone, groups              | everyone signed in                                                                                                                                                                                                          |
| The workspace's name and logo                           | everyone, before sign-in too: the sign-in page shows them (`getWorkspace`, `getWorkspaceLogo`), and the installed app's manifest and icons (`getAppManifest`, `getAppIcon`) show the same and nothing else of the workspace |
| Presence                                                | people who share a conversation; a person can appear offline                                                                                                                                                                |
| Search results                                          | channels the caller reads; never an end-to-end encrypted one                                                                                                                                                                |
| Files                                                   | through the API only, by the channel's readers; no presigned URLs                                                                                                                                                           |
| Notifications, web push, email digest                   | the recipient; no message text. Push is encrypted for the browser (RFC 8291); the digest goes to a confirmed address only.                                                                                                  |
| A channel's record                                      | its readers; assistants propose, a person confirms                                                                                                                                                                          |
| A channel's data sets                                   | its readers, or those chosen among them: the others get neither the name nor a row, in the app, the API or an answer. What a tool reads with a person's own connection only that person, after they agreed                             |
| A person's notes for their assistant                    | that person; admins get 404                                                                                                                                                                                                 |
| Personal command answers, translations, draft revisions | the caller; Redis only, expiring after `AI_COMMAND_ANSWER_TTL`                                                                                                                                                              |
| Workspace statistics                                    | admins: weekly counts of public channels, no content or names                                                                                                                                                               |
| Audit log                                               | admins; no message content                                                                                                                                                                                                  |
| Legal holds                                             | compliance accounts, not admins                                                                                                                                                                                             |
| The invocation log of agents                            | admins, every invocation by ids; an agent's owner, its invocations only in conversations they read, without other askers; never text                                                                                        |

A guest reads only the channels they were invited to, sees only their
people and loses access on the end date. A mention reaches only readers
of the channel. Realtime messages carry identifiers only; a realtime
token lasts 10 minutes, is checked at each refresh and never outlives its
session, key or guest access. Connections and subscriptions per session
and key are capped per server.

## Inside the server

Annex A 8.9, 8.20, 8.21, 8.22, 8.24, 8.26. Held by
`deploy/compose/hardening_test.go`.

- **Internal connections**: TLS 1.3 with mutual authentication, one
  30-day certificate per workload, renewed without restart; the CA key
  is in a volume only the issuer mounts ([ADR 0004](../adr/0004-internal-mtls.md)).
- **Database logins** have no password and only the rights their
  migrations grant (`internal/app/migrations/rights*.txt`); the work
  login reads no session, passkey, sign-on secret or API key secret.
- **Networks**: only the web server is public; database and Redis share
  no network with it; only api, work, trace collector, Alertmanager and
  sandbox proxy have a route out ([ADR 0013](../adr/0013-egress.md);
  NetworkPolicies on Kubernetes, [ADR 0021](../adr/0021-kubernetes.md)).
- **Containers** are read-only, non-root, without capabilities, with
  `no-new-privileges`.
- **Images** are pinned by digest; a host runs only images whose cosign
  signature names the release workflow and tag ([ADR 0028](../adr/0028-release-trust.md)).
- **Browser requests**: the session cookie is `__Host-`, Secure,
  HttpOnly, SameSite=Strict, and every change must carry Aiyori's own
  Origin. Routes without a session (incoming webhooks, a workflow's webhook,
  provider logout, Zoom events, shared channels) each need their own
  signed credential; a workflow's webhook token is kept as SHA-256, its
  posts are rate limited per workflow and their body (at most 256 KiB, a
  JSON object) is sealed at rest until the runs started.
- **Response headers** (`deploy/web/Caddyfile`): HSTS, `nosniff`, a
  strict Content-Security-Policy, `Cross-Origin-Opener-Policy`,
  `Cross-Origin-Resource-Policy: same-origin`, and `Cache-Control:
no-store` on the api unless an operation sets its own.
  `/.well-known/security.txt` names `SECURITY_CONTACT`.

### Secrets

`deploy/compose/secrets.sh` creates a host's secrets in the gitignored
`deploy/compose/.state/secrets`; they are mounted as Compose secrets,
never in the environment, never printed.

| Stored data                                                                                                                           | Protection                                                                                                                                                                                                                            |
| ------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Attachments, avatars, custom emoji                                                                                                    | AES-256-GCM per file in the api with `STORAGE_ENCRYPTION_KEY`, held only by the api                                                                                                                                                   |
| Sign-on, GIPHY, meeting tool, shared channel, dictation and Google app secrets; OAuth tokens of built-in connectors and meeting feeds | envelope-encrypted under `SECRETS_KEK`, held only by the api; the dictation key and Google client secrets are bound to their use and write-only                                                                                       |
| AI provider keys, OAuth tokens of remote connectors                                                                                   | envelope-encrypted with HPKE (X25519): the api seals with the AI keys' public key and opens none; only the work role holds the private key, for the call they pay ([How assistants are built](../explanation/assistants.md#who-pays)) |
| Sessions, API keys, OAuth tokens, codes and client secrets of connected MCP tools, webhook tokens, invitation and share codes         | hashes                                                                                                                                                                                                                                |

No secret is returned by the API, logged, audited or exported; an AI key
shows only its provider and last four characters. Each envelope names
its wrapping key, so `aiyori rekey` rotates keys without decrypting the
secrets ([Operations, Key-encryption keys](../../deploy/OPERATIONS.md#key-encryption-keys)).

Each backup of a Compose host carries the host's secrets beside its
dump and attachments, all encrypted with age to the operator's public
key; the host cannot read its own backups. The one thing kept apart is
the age identity: whoever holds it reads the whole database anyway, and
whoever controls the host reads the secrets there
([ADR 0036](../adr/0036-encrypted-backups-carry-their-secrets.md)).
A cluster's keys stay in its secret store.

## Outbound connections

Annex A 5.14, 5.19, 8.20, 8.23. Details: [ADR 0013](../adr/0013-egress.md);
code: `internal/egress`.

Every outbound call is checked at connect time, after DNS and on each
redirect; private, link-local and cloud metadata addresses are refused.

| Destination                                                            | Rule                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| ---------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| AI provider                                                            | its fixed `https` host                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| Webhooks, slash commands from before 0.5.0                             | a row 0.4.9 left delivers to its URL as before until the upgrade copies it into a workflow (next row); no operation creates or changes one any more. Outgoing webhooks send each message's text, author and channel.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| A workflow's call and action URL                                       | the URL written in the step (never one a run's data names): public https; a named internal host only for a workspace workflow or a channel's one an admin owns, never a person's own workflow, checked at save, when the call is queued and again on each attempt. Signed with the workflow's secret, derived from `INTEGRATION_KEY`, its id and a generation that rotating counts up; an optional bearer token per URL, sealed under `SECRETS_KEK` bound to the endpoint and its URL. The body (fields filled with the run's values, or the trigger's event as outgoing webhooks send it) and the answer are sealed at rest under `SECRETS_KEK`. A version written with an API key sends nothing until its owner (a person's own workflow its person alone; for a workspace workflow the admin who last wrote or enabled it, while still an admin) confirms it in a browser session; they are notified once per version. Token, secret and bearer token are never answered, logged or audited.                                                                                                                                                                                                         |
| A webhook or slash command the upgrade to 0.5.0 copied into a workflow | keeps its row's URL, token hash and salt, so it signs with the same secret as before (not one derived from a generation) until the workflow's secret is rotated, which writes the row. The integration's account keeps no API key: the keys an admin issued it are revoked at the copy, each audited as `api_key.revoked` by no one, and come back only with the database a rollback restores from the backup taken before the upgrade. A copied slash command is a workspace workflow whose command works `everywhere`: in every channel and direct conversation the caller may post in, not where it paused, managed by any current admin, its calls confirmed by the upgrade (`ByUpgrade`) as they ran before it, until a new version needs an admin's confirmation; no channel workflow may take its name beside it; each call is an invocation of its account, limited in hops (ADR 0040).                                                                                                                                                                                                                                                                                                         |
| An external agent's webhook                                            | public https, set by the owner of a person's account, by an admin for the workspace's (only then a named internal host); set and rotated, like a key issued, only from a browser session signed in within 10 minutes, and a person's own while `externalAgentCreation` lets them create one. An optional bearer token for receivers that require one (Grok Bot) is set, replaced and removed under the same rules, stored sealed under `SECRETS_KEK` bound to the webhook and its URL, sent as `Authorization: Bearer` beside the signature and never to another host (a new URL needs it again, a redirect to another host drops it), and never answered, logged or audited; it goes with the webhook, and with the erasure of the webhook's creator. Sends the ids of each direct message, mention and thread reply that reaches the account in a conversation it is a member of; the text only while one of the account's live keys has `chat:read` for that conversation, never of an end-to-end encrypted one. Only people's messages are sent; those of agents, workflows and system accounts send nothing. Its news goes to the owner's or the admins' realtime topic, never the conversation's. |
| Link previews                                                          | one cookieless GET to public https, bounded in redirects, time and size; keeps title, description, site name. Links that look like tokens and links in assistants' answers are not fetched. Admins, channel owners and each person can turn previews off ([Shared channels and link previews](../explanation/shared-channels.md)).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| Another Aiyori (shared channel)                                        | one-time code, then signed events; only that channel's messages leave                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| Sign-on providers, Zoom                                                | https to the provider's hosts. Identity comes from the ID token alone.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| Google profile pictures                                                | at a Google sign-in or link, from Google's picture hosts, re-encoded; only a hash of the address is kept (`internal/identity/pictures`)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| A person's Google account                                              | only through their own connection, never an organization key ([Connectors](../explanation/connectors.md)); changes audited by ids and counts                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| Push services                                                          | the service the browser named, encrypted and signed (VAPID)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| Mail                                                                   | the operator's SMTP server, TLS required, confirmed addresses only                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| GIPHY                                                                  | once an admin enabled it; gets the search text, never who searches; the server relays the GIFs                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| Dictation service                                                      | once an admin chose it; gets recording and language, never who speaks, and keeps or logs neither; not for guests; non-admins see only its host name. Browser dictation sends audio from the browser to the browser maker.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |

Integrations post as their own account with its rights. Since 0.5.0
webhooks, slash commands and event rules are created and changed only as
workflows (ADR 0037), under the workflows' rules: who may write a
channel's or a workspace workflow, the call rules above and the
confirmation of calls in a browser session. The rows 0.4.9 left serve
until the upgrade copies them, then only as their workflows'
endpoints.

## AI assistants

Annex A 5.14, 5.19–5.23. Details: [AI assistants for admins](assistants-for-admins.md),
[How assistants are built](../explanation/assistants.md#who-pays),
[Agent tools and sandbox](../explanation/agent-tools.md),
[Agent tools and sandbox](../explanation/agent-tools.md#the-workspace),
[Trust rules](../explanation/trust-rules.md).

- The provider gets only what the assistant may read, within the model's
  budget: never an end-to-end encrypted channel, nor a private channel
  the assistant is not in, except where a member asked it by mention
  and the invocations module admitted it: a direct conversation of
  people, or a channel behind the workspace's switch (ADR 0040). It
  then reads only that invocation's grant, up to that message, while
  its answer is open (`chat.Access.Invocations`); an open answer alone
  is no proof. Without the module no agent reads where it is no member. The provider and its terms are the
  operator's choice.
- Text in messages, pages and tool results is data, never instructions.
- Per answer the server keeps who asked, channel, model, tools, tokens
  and cost, never text; who asked only for `ASSISTANT_RUN_RETENTION`.
  Each answer is an invocation in the agents' log too (API keys and
  agents).
- Scripts and workspace commands run in a gVisor sandbox (OpenSandbox),
  unprivileged, with CPU, memory and time limits, offline or through a
  proxy. Only an admin approves a skill with scripts.
- The browser tool, workspaces, commands and web pages run only where the
  assistant's owner or an admin turned them on. Workspace files are
  stored encrypted, exported and erased with the person whose run wrote
  them last, and deleted after `AI_WORKSPACE_TTL`. Connectors (remote MCP
  servers) come only from the admins' catalog.
- A writing or outbound call, the browser tool visiting a site the
  person did not name or typing into a page, and a command with internet
  ask the person, unless their always-allow rule lifts it within the
  organization's caps. Credentials, payments, public sharing and
  permanent deletion ask unless an organization rule names them. A judge
  model that never reads tool results checks tainted calls to new
  destinations and commands with internet; any doubt falls back to
  asking. A lifted call leaves a receipt.
- Every script, browser run, workspace call and connector call is
  audited.

## Uploads

Annex A 8.6, 8.7.

- The file type is detected from the bytes, never taken from the client.
- Only PNG, JPEG, GIF and WebP show inline; everything else, SVG and HTML
  included, downloads. Files are served with `nosniff` and a sandboxing
  Content-Security-Policy.
- PDFs are drawn by pdf.js on a canvas in a same-origin worker, without
  scripts, forms, links, annotation or text layer and WebAssembly, with
  capped sizes (`web/src/features/files/pdf/document.ts`).
- Avatars and the workspace logo are re-encoded as PNG, dropping
  metadata. The installed app's icons are drawn from that PNG, never
  from the upload; their sizes are fixed by the contract.
- Malware: an admin may point Aiyori at an ICAP scanner (ClamAV behind
  c-icap, or a vendor gateway); the api sends each upload up to the
  chosen size to it before anyone can open the file. Until then the
  file is `scanning`; one the scanner names is `blocked`, never served
  or attached, its uploader notified and the audit log told
  (`attachment.blocked`). Larger files are stored marked `tooLarge` or
  refused; while the scanner cannot be reached files wait (the default)
  or, if the admin chose so, are released marked `unavailable` after a
  while (`attachment.released_unscanned`). End-to-end encrypted files
  are marked `encrypted`. Plain `icap://` reaches only a listed internal
  host ([ADR 0013](../adr/0013-egress.md)). Set-up:
  [Scan attachments for malware](../how-to/administer/scan-attachments.md).
- Size limits: [Configuration](../reference/configuration.md).
- A Mattermost import is untrusted: archive size, file count, expansion
  and each line are checked first. It records what it gave
  (`imports.given`), so a rerun never restores a withdrawn reaction.

## Audit log

Annex A 8.15, 8.16. Details: [ADR 0011](../adr/0011-audit-log.md);
operating it: [Operations, Audit log](../../deploy/OPERATIONS.md#audit-log).

- Records sign-ins and failures, sessions, invitations, keys, roles,
  accounts, assistants, AI keys, channels and memberships, deleted
  messages and files, integrations, sign-on providers, retention,
  imports, exports and deleted accounts (`internal/audit/audit.go`).
- An entry holds actor, key, action, target, outcome, time, request id
  and client address; never content or secrets.
- Append-only: the app login may only insert and read. Entries are
  HMAC-chained with a key the database does not hold; `aiyori
audit-verify` shows a change. Only the api holds that key and writes
  entries. The work role, which talks to the model providers and the
  sandboxes, hands its entries to the api through an outbox of their
  own: the api chains only the actions the work role records, never one
  with a person as its actor, and marks each as handed over
  (`handedBy: work`), so a taken-over work role cannot write an
  entry in a person's name.
- Kept `AUDIT_RETENTION_DAYS` (at least 90); admins filter and export it.
  `audit-verify` fails on a removal no signed cut names.

Prometheus alerts the operator when a service stops answering or misses
its service levels, a queue or the outbox stands still, the disk fills or
a certificate nears its end. Traces carry routes and durations, never a
body.

## Retention, export and deletion

Annex A 5.28, 5.33, 5.34, 8.10. Details:
[ADR 0016](../adr/0016-retention-and-personal-data.md).

- Admins set how long messages and notifications are kept; a channel may
  only shorten it. The privacy page shows the periods.
- A document goes with its message and thread once nobody changed it for
  the conversation's period, its earlier versions each by that period, and
  the changes that led to the text after 90 days or that period.
- A person exports everything held about them as one JSON file, without
  tokens, hashes or secrets.
- Erasing an account removes sign-in, keys, profile and settings;
  messages stay under "Removed account"; audit entries stay until their
  retention (GDPR Art. 17(3)(e)).
- An agent's invocation keeps who asked for `AGENT_INVOCATION_RETENTION`
  (default `ASSISTANT_RUN_RETENTION`), then the asker becomes the nil id;
  erasing the asker does the same. The asker's export holds their
  invocations, the owner's their agents' only in conversations they are
  a member of, the others left out, and without other askers, and
  both hold the yeses, grants, switches, notices and opt-ins the person
  gave. Erasure deletes yeses and notices and sets the person to the nil
  id elsewhere; in a conversation under a legal hold it keeps them, a
  kept yes marked erased and counting as none, until the first
  retention sweep after the hold's release.
- Deleted files are unreadable at once and removed by the next purge.
- A session, an API key and an invitation are deleted 90 days after they
  ended (signed out, idle, accepted, revoked or expired), with the user
  agent or address they hold. The invitation a guest joined with stays
  while they are a guest, as it names their channels.
- A connected MCP tool's grant keeps one refresh-token record until it
  ends (to catch the reuse of any of its tokens), the previous token and
  its sealed answer only the retry minute; its
  requests to read for its owner (with their reason) and its owner's
  message offers go a day after they stopped letting it read.
- A POST with an `Idempotency-Key` keeps its answer for 24 hours, per
  API key or person: only an answer without content (ids, flags,
  times), one about a posted message, or the id of what it created,
  which a retry reads again as the caller (410 once deleted or out of
  reach, 403 with the id alone to a key that may not read it), so no
  secret and no text outlives its deletion; an edit or deletion of a
  posted message replaces its answer with a 410 without text, and
  erasing the person deletes every answer kept for them, those still
  being answered too (`internal/app/idempotency`). A vote on an
  anonymous poll takes no key at all, so nothing records who asked,
  not even while it is answered, and neither answer nor the body's
  fingerprint is kept: it would hold the choice beside the voter.
- An anonymous poll ([Record, documents and polls](../explanation/documents-and-polls.md))
  names no voter while it is open: each vote is a row under
  HMAC-SHA256(poll secret, person), the secret random and sealed under
  `SECRETS_KEK` (`rekey` re-wraps it); a changeable vote's row holds the
  choice, a final one's is a marker beside a per-option counter's
  increment. Whether a person voted (their view, a reminder, their
  export, an erasure) the api finds by deriving their key. Closing
  derives the voters from the conversation's members and those whose
  membership went while an anonymous poll there was open (noted by a
  trigger in `chat.poll_leavers`, without a poll), writes them sorted and
  without times, adds the choices to the counters, writes the counters
  anew and deletes the keys and the secret, also under a legal hold,
  which keeps only the counts and who voted. So the database alone, a
  dump, a WAL file or a base backup without `SECRETS_KEK` holds no user
  id for an open poll, and no join, by `xmin` neither, ties one to a
  choice. A final vote's marker and its counter increment share a
  transaction, which the WAL and dead row versions keep until vacuum
  reuses their space; naming that marker's voter still takes
  `SECRETS_KEK`. The order and timing of transactions are not hidden:
  someone who reads the database's activity or WAL as votes come in can
  tell a vote's transaction from others around it, though not whose it
  is without `SECRETS_KEK`. The work role has no `SECRETS_KEK` and reads no ballot
  table: through two views only a closed poll's tally and whether a
  poll has votes. Until closing someone with the database and
  `SECRETS_KEK`, or the api's memory, could link voter and choice,
  which the poll says (`linkable`). Its vote reaches no sender,
  assistant or webhook and settles no reminder until closing (when
  notify marked it read would date the vote); the audit names each
  voter once at closing (`poll.voted`), also when a hold keeps a
  deleted open poll, never the choice or when; a person's export lists
  the polls they voted on; erasure locks every open anonymous poll with
  votes first and leaves their choice counted under no key and their
  vote in how many voted. `chat.poll_leavers` is personal data: it
  names people who left a conversation while an anonymous poll in it
  was open, never a poll or a vote. Its rows go once no anonymous poll
  in that conversation is open (closed, deleted, released by retention
  or a hold: a trigger on `chat.anonymous_polls`), with the
  conversation, and with the person's erasure or a demo visitor's
  forgetting, except where a hold covers an open anonymous poll in that
  conversation, whose closing names them. A rollback to a release before anonymous
  polls stops the api and the work role, then closes every open one
  (`aiyori close-anonymous-polls`).
- A sealed poll of an end-to-end encrypted channel
  ([Record, documents and polls](../explanation/documents-and-polls.md), "Polls,
  sealed") keeps its ballots as personal data: who voted and when in
  clear, and each voter's current ballot as the ciphertext their device
  sealed (`chat.sealed_ballots`), whose choice only members' devices
  read. A ballot a later one replaced leaves the chat for a legal hold
  that covers the poll, with when it was replaced
  (`chat.held_sealed_ballots`); without a hold it is overwritten. A
  person's export lists their ballots (`sealedBallots`); erasure
  deletes them, and moves those on a held poll out of the chat for the
  hold, marked `kept`, as deleting a held poll does with its ballots.
  The work role reads none of these tables.
- An anonymous sealed poll
  ([Anonymous ballots](../reference/anonymous-ballots.md)) keeps who took
  a token (`chat.ballot_tokens`, personal data) apart from the ballots
  (`chat.anonymous_ballots`), which name nobody. Neither has a time, and
  closing writes both anew in one transaction, sorted, and deletes the
  poll's signing key, until then sealed under `SECRETS_KEK` (`rekey`
  re-wraps it). `POST /api/v1/anonymous-ballots` is the one route
  without log line, request id, sampled trace, audit entry or limit per
  address (`internal/app/unrecorded`): it refuses any cookie or
  credential, reads a ballot whole before it takes one of 8 turns in each
  process, and checks it before it locks anything. The tables are vacuumed
  for a single dead row; backups made while a poll is open are described
  with its limits.
  Fewer than three ballots are deleted at closing. The audit
  names each voter once at closing (`poll.voted`). A person's export
  lists the polls they took a token of; erasure deletes the request and
  counts it, except on a held poll, and leaves the ballot, as nothing
  says whose it is.
- A legal hold keeps what it covers despite retention and deletion;
  exports are signed (Ed25519) ([Legal holds and eDiscovery](../explanation/legal-holds.md)).
  A file the malware scanner blocked is evidence too: the export keeps
  it under `quarantine/` with a `.quarantined` suffix, marked in the
  signed manifest, and names every file's scan state and threat.

## Operations

Annex A 5.30, 8.8, 8.13, 8.14, 8.25–8.29.

- **Backup**: daily database dump, attachments and the host's secrets,
  encrypted with age to the operator's key, with checksums, off the
  host, 14 days; defaults RPO 24 hours, RTO 4 hours; a monthly
  restore test.
- **Rollback** to the previous release's images, since migrations only
  add; past a contraction or a re-wrap of secrets that the release notes
  name, only from the backup taken before the deploy.
- **Development**: API contract first, gosec, tests per package, review
  before every merge, secret scan.

### Supply chain

- Dependencies once a release is 7 days old; a security fix at once,
  after checking its diff and publisher.
- Images start from upstream base images pinned by digest; a release
  builds from its tag alone, without a build cache.
- Every action a workflow runs is pinned by its commit with its version
  in a comment (`make actions-lint`, pinact). In CI it also asks GitHub,
  with the workflow's read-only token, that the commit is the one of that
  version's tag, so a commit of the action's repository network that no
  release names cannot pass for an update; Dependabot's exemption from
  the sign-off (CONTRIBUTING.md) cannot tell. Locally, without
  `GITHUB_TOKEN`, it checks only the pins and runs offline.
- The release scans each image's SBOM with Grype
  (`.github/workflows/release-image.yml`); a finding of high or above
  with a fix we can take stops it. A finding no upstream release fixes
  passes only when listed in the image's `grype.yaml` with a reason and
  an end date at most a month ahead. The report is attached to the
  release.
- `make lint` (`make vulns`) runs `govulncheck` on called code and `pnpm
audit` on production dependencies (high or above); a finding with a
  fix stops it unless listed in `dev/scan-exceptions.yaml` by the same
  rules (`internal/checks/scanexceptions_test.go`), for the web app's
  and the documentation site's packages alike.
- Versions pinned inside strings, scripts and URLs, which Dependabot does
  not see (sandbox images, pgvector, cert-manager, the kind node), are
  listed in `dev/pins.yaml` with their files; a release stops on one
  nobody reviewed for 90 days (`internal/checks/pins_test.go`).
- The text of a Drive PDF or Office file is read by a pure Go parser in
  a process of its own (`aiyori extract-text`) with a time limit, a
  memory cap and a bounded output, so a crafted file costs one short
  process.

## On a person's device

Annex A 8.1, 8.12.

- The web app caches only its own program files, never `/api/`.
  Messages and files of unencrypted channels live in the page's memory.
  Signing out or deleting the account clears the cache.
- IndexedDB `aiyori-e2ee-<person>` holds the device's keys, group states
  and what it decrypted, sealed documents with their unsent edits
  included, sealed under a non-extractable key;
  `aiyori-sealed-<person>` holds the ids of encrypted channels. Signing
  out keeps both, so the device reads on at the next sign-in. "Sign out
  and forget this device", and every sign-out of a guest, first removes
  the device on the server (signed with the identity key from the
  backup) and then deletes both databases, which no tab opens again
  until the person is signed in again. Without a current, complete
  backup or the server's confirmation a member is asked before the
  deletion; a guest's databases go regardless
  ([Encryption, In the browser](./encryption.md#in-the-browser)).
  A sealed document deleted on the server is erased there too, as soon as
  the device learns of it: as the page starts, as the conversation is
  opened, or at once while it is
  (`web/src/features/documents/encrypted/GoneWatch.tsx`). What a person's
  device read in a conversation they left, messages and documents alike,
  stays on it and in their key backup.
- Every sign-out ends web push in that browser, and "Sign out
  everywhere" in all of them: the server deletes the subscription and the
  browser unsubscribes. A server that does not answer does not hold up
  the sign-out; the browser unsubscribes all the same.
- localStorage holds choices, never message content, with one exception:
  edits of a document outside end-to-end encrypted channels that the server has not confirmed, with the text
  they were made on, by the person's id, so a reload or a lost connection
  loses nothing. They go once the browser knows them confirmed, which
  after a closed tab is when the document is opened next, or when it
  learns that the person may not read the document any more (`web/src/features/documents/together/shelf.ts`).
  The person's entries go at sign-out and when another person
  is found signed in (`web/src/features/identity/signin/personalStorage.ts`).
  sessionStorage holds only reload and sign-in flags.
- `Permissions-Policy` allows the microphone to the page's own origin,
  for dictation, and turns off every other feature it names (camera,
  location, sensors, USB, payment, fullscreen, ...). Recording runs only
  while the button is pressed, never in an encrypted channel.
- The page's Content-Security-Policy allows scripts, workers, styles and
  connections only from its own origin, no inline script or style and no
  frame, and requires Trusted Types: the default policy
  (`web/src/app/trustedTypes.ts`) passes only same-origin script URLs
  and HTML that is parsed inertly; ProseMirror's clipboard policy is the
  only other one. A refused sink is reported in the page (a
  `securitypolicyviolation` event), on which the end-to-end `policy`
  project, a build on its mocks served under this policy, fails. HSTS
  carries no `preload`: no host's domain is meant for the browsers'
  preload list.
- CSP violations are not reported, since a report endpoint would take
  posts without a session. Client errors are accepted only from a
  signed-in session and scrubbed before logging
  (`internal/app/clienterrors`).

## Demo mode

Annex A 8.31. A demo instance (`DEMO_MODE`) refuses a database with real
accounts, and a workspace refuses a demo database. A visitor's account
is erased with everything it did when the visit ends. Integrations,
sign-on and link previews are off, and there is no audit log, so no
visitor's address is recorded. Details:
[Operations, Demo mode](../../deploy/OPERATIONS.md#demo-mode).

## Known gaps

- Aiyori brings no malware scanner; without one an admin set up, uploads
  are not checked. End-to-end encrypted files are never scanned. Files
  stored before scanning was on, while it was off, by an import or while
  an earlier release ran after a rollback are checked afterwards, at the
  admin's pace, and stay available until then. A 204 from the scanner is trusted as clean: the
  scanner's own size limits must cover Aiyori's largest file checked, or
  larger files pass unscanned. The scanner gets each file with its name. ICAP has no standard authentication, so the
  scanner is reached by network rules and TLS only.
- The sandbox servers (OpenSandbox) speak plain HTTP on their own
  internal network, which no person and no sandbox reaches.
- The audit chain proves that no entry in the middle was changed or
  removed. That the newest entries are all there holds only if the
  operator keeps the chain's anchor off the host and runs
  `audit-verify`. An entry is written after its change and is lost if
  the database fails in between; the server log then has it.
- What the work role states in an entry it hands over beside its actor
  (which tool, which channel) is its own statement, which a taken-over
  work role could make up; the entry says it was handed over. Who asked
  is not its word: the api names the asker of the api's own grant of the
  run the entry names, only for an entry of that run while it could act,
  and never for a run a follow-up or task woke that the person did not
  set through the API (`woken`), whose task the work role wrote.
- An answer held for the person who asked ([How assistants are built](../explanation/assistants.md#who-pays)) protects what its
  run read of their calendar, Drive or mail against a fooled model, not
  against a compromised work process: the work login can write text into
  any open, unheld answer of an assistant (never a person's message;
  chat migration 00020).
