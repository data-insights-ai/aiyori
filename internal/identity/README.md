# identity

Who uses Aiyori and how they prove it: people with passkeys or single
sign-on and sessions, service accounts with API keys, assistants'
accounts (their model and instructions are `internal/modules/assistant`'s),
the roles `admin` and `member`, invitations, profiles and avatars; and
the workspace with its name, logo, language, time zone and rules
(`docs/adr/0008-passkeys-and-server-side-sessions.md`,
`docs/adr/0009-api-keys-and-scopes.md`, `docs/explanation/sign-on.md`).
It owns the schema `identity`.

| Path | Holds |
|---|---|
| `*.go` | the root: `Kernel`, which the parts build on; `Service`; a request as a `Principal` (`principal.go`); an access token as a grant's caller (`oauth.go`); shared types; the reads every module asks (`users.go`); demo mode's checks (`demo.go`); ports (`ports.go`) |
| `postgres/` | `Store` on the schema `identity`; migrations, queries, `gen/` |
| `redis/` | `Ceremonies`: passkey challenges |
| `webauthn/` | `Authenticator`; `webauthn/webauthntest` is a software authenticator |
| `accounts/` | registration, passkey sign-in, roles, disabling and enabling, creating accounts: the transactions spanning parts |
| `passkeys/` | a person's passkeys and removing one |
| `waysin/` | the check that one way in remains: an account's passkeys and links (`Of`), the last admin, an emergency account under SSO only |
| `emergency/` | the emergency accounts under SSO only, and what turning SSO only on ends (docs/explanation/sign-on.md) |
| `provisioning/` | accounts an identity provider manages over SCIM (docs/explanation/provisioning.md); the scim module speaks the protocol |
| `signon/` | single sign-on: providers, links, rules, the flow, SAML, back-channel logout; `oidc/` and `saml/` are its flows on rho-kit |
| `pictures/` | avatars, the workspace logo, its squares in any size (`Logo`) and the installed app's name and icons |
| `externalagents/` | the accounts of agents that run outside (service accounts, the workspace's and people's own), assistants' accounts, a script run's keys |
| `people/` | directory, profiles, preferences, the admins' account list |
| `records/` | export and erasure of an account, the people an import brings |
| `visitors/` | demo mode's visitors and personas |
| `invitations/` | issuing invitations; accepting one runs in the registration's or sign-on's transaction |
| `guests/` | guests' terms and their sweep (docs/explanation/guests.md) |
| `sessions/` | a person's sessions; starting one runs in the sign-in's transaction |
| `keys/` | issuing and revoking API keys, and a connected MCP tool's grant, which is one |
| `oauth/` | the authorization server of MCP clients (docs/explanation/mcp-oauth.md) on rho-kit's OAuth 2.1 server, which speaks the protocol: the store and grants it asks for, consent, clients registered in advance, reading for the owner, the sweep |
| `settings/` | changing the workspace's settings |
| `hosts/` | the workspace's internal hosts (ADR 0013); `Allowed` answers the egress client |
| `notices/` | notices a person must get about their account, sent by the delivery module's worker |
| `parts/` | `Parts`, the services the modules call |
| `httpapi/` | the operations tagged `identity`, and the OAuth protocol endpoints (`x-endpoints`); session, API key and access token middleware, the Origin check, scopes, the MCP endpoint's challenge |
| `identitytest/` | in-memory fakes of the ports |

Each part is a package on the `Kernel`; a part with tables has its own `Store`.

## Ports

- In: other modules get the caller with `identity.PrincipalFrom(ctx)`
  (scopes in `Principal.Allows`, a channel-limited key's channels in
  `Principal.Reaches`), ask `Service.Addable` whether the caller may
  bring accounts into a conversation (the only gate for adding),
  `Service.Active` which accounts are enabled, and `Service.Directory`
  for names and avatars. Modules never read the `identity` schema.
- Out: `Store`, `Ceremonies`, `Authenticator`, `BlobStore`, `Channels`,
  `Audit`, `AccountMail` (implemented by the delivery module).
- Events through the outbox, in the change's transaction:
  `account.created`, `account.disabled`, `profile.updated`,
  `preferences.changed`, `role.changed`. Audit entries go through
  `Audit` after the commit.

## Rules

- A key limited to channels never acts workspace-wide (`ActsAsAdmin`).
- Accepting an invitation and starting a session open no transaction;
  they run in the caller's.
- `Service.Bootstrap`, called by the `invite` role, is the only way to an
  account without an admin.
- Single sign-on finds an account by the provider's subject, not by
  e-mail; the one exception is in `signon/accounts.go`.
- Names a person types with characters that hide or reverse text are
  refused (`NormalizeName`); names from a provider or an import are
  cleaned (`CleanName`).

## Lock order

Every transaction that changes who may sign in takes its rows in this
order, skipping those it does not need:

1. **The sign-on rules**, the workspace row: shared to read them as they
   stay, locked to change them. Settings changes lock it first too.
2. **The passkeys**, by id (`LockPasskeys`, `LockPasskeysOf`,
   `LockPasskey`). A passkey sign-in updates its passkey first and reads
   the rules after it without holding them.
3. **The admins**, by id (`LockAdmins`).
4. **The account** (`LockUser`, `waysin.Of`): every removal of a
   way in, a passkey or sign-on link added to an existing account, a
   provider's change of a managed account, an adoption, a deletion, and
   every new session (`sessions.Start`), key, grant and invitation, which a
   disabling or a demotion ends or stops.
5. **A provider**: an unlinking shares the account's providers; deleting
   a provider locks it first (`LockSignOnProvider`).

Groups and their channels (docs/explanation/user-groups.md) come after these. They are
changed in their own transactions but for one: a provider's removal of
an account locks the provider's groups it is in last, by id
(`provisioning.Groups`). Legal holds' advisory lock
`chat.holds` (docs/explanation/legal-holds.md) stands outside this order. The integration tests
in `postgres/` race the pairs that share rows.

## The workspace

One row, `identity.workspace`. Admins change it; everyone signed in
reads it; its name, logo, language and time zone are public for the
sign-in page and the installed app's manifest and icons. Each rule is
enforced where its action happens:

| Rule | Enforced in |
|---|---|
| who invites (`Invitations`) | `Service.Invite`, `Service.Invites` |
| who notifies a whole channel (`NotifyAllMembers`) | `messages.Service.Post` and `Edit` |
| who creates channels (`ChannelCreation`) | `chat.Service.CreateChannel` |
| who creates groups (`GroupCreation`) | `groups.Service.Create` |
| edit and delete windows | `messages.Service.Edit`, `messages.Service.Delete` |
| largest upload, files per message | `files.Service.Upload`, `messages.Service.Post` and `Edit` |
