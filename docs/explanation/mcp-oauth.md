# OAuth for MCP clients

The decision is part of [ADR 0040](../adr/0040-agents.md); this page holds how it works and why.

An AI tool reaches Aiyori over `/api/v1/mcp` with an API key (ADR 0009,
[Agent tools and sandbox](../explanation/agent-tools.md)). A person creates a service account of their own, issues it a
key in the browser and pastes the key into the tool. That is four steps,
a secret in the clipboard and in the tool's settings file, and a key
that lives up to a year whether the tool is still used or not.

MCP clients (Claude, ChatGPT, IDEs) connect in one click to servers that
follow the MCP authorization spec (2026-07-28): OAuth 2.1 with PKCE,
Protected Resource Metadata (RFC 9728), Authorization Server Metadata
(RFC 8414), resource indicators (RFC 8707), and a client registered in
advance, by Client ID Metadata Document, or by Dynamic Client
Registration (RFC 7591). The person signs in, sees what the tool asks
for and says yes.

ADR 0009 keeps OAuth client credentials out: scripts of one organization
need no more than a key. A tool a person uses is another case: it
connects with the interactive flow on this page, so an API key is no
longer the only bearer credential a tool can hold.

## Aiyori is its own authorization server, for MCP only

- Aiyori already signs people in (passkeys, ADR 0008; single sign-on,
  [Single sign-on](../explanation/sign-on.md)), so it issues the tokens itself. No outside authorization
  server and no token passthrough.
- `/api/v1/mcp` is the only resource. A call without a valid token gets
  401 with `WWW-Authenticate: Bearer resource_metadata=...`; the
  metadata (`/.well-known/oauth-protected-resource/api/v1/mcp`) names
  the issuer and the scopes of `internal/identity/scopes.go` that
  consent can grant.
- A token is bound to that resource (RFC 8707) and refused by REST, A2A
  and AG-UI. MCP's `call_api` runs the operation through the API's own
  handler, as with a key, so a token gets nothing over MCP that its
  scopes do not allow over HTTP.
- PKCE with `S256` only, no implicit or password grant, `iss` in every
  authorization response (RFC 9207), and the metadata says so
  (`code_challenge_methods_supported`,
  `authorization_response_iss_parameter_supported`).
- The protocol endpoints (token, registration, revocation) live under
  `/api/v1/oauth/` and are routes outside the contract (`x-endpoints`,
  `x-access`, ADR 0003): the client calls them without a session, with
  PKCE, its client id and per-address caps as its proof. They carry no
  tag, so they add no scopes; the RFCs are their contract. Outside
  `/api/` are only the two `.well-known` documents and the web app's
  consent page, which the metadata names as `authorization_endpoint`.
- The consent itself, and listing and revoking grants, are operations of
  the contract under `identity`; consent is `x-api-key: false`.

## Client registration

All three ways of the spec are offered, in the order clients try them:

- **Registered in advance** by an admin: the client is verified, and its
  name is shown as given. Registering or changing one creates access, so
  it is an operation under `identity` with `x-api-key: false` and a
  recent sign-in, audited and mailed to every admin; an admin key may
  list and delete them, as for keys.
- **Client ID Metadata Documents**: a client whose `client_id` is an
  `https` URL is looked up there, through the egress guard (ADR 0013),
  with size and time caps. The document's `client_id` must equal the
  URL, and its redirect URIs are the only ones allowed.
- **Dynamic Client Registration**, which 2026-07-28 deprecates and
  keeps for older clients: `POST /api/v1/oauth/register`, without a
  key, capped per address and in all. A burst stops only this way;
  metadata documents keep working. A registered client that no person
  has granted within 24 hours is deleted.

Redirect URIs match exactly. Allowed are `https`, loopback
(`localhost`, `127.0.0.1`, `[::1]`, any port) and a private-use scheme
in reverse-domain form (RFC 8252) for native apps.

**What consent shows about the client.** Anyone can claim a name, so
the page shows where the client is proven: the host of its metadata
document's URL, or the redirect host. A client whose redirect is
loopback or a private-use scheme, and every dynamically registered
one, is marked: "Aiyori cannot confirm which app this is", since any
program on the device could claim the name.

A workspace setting `mcpOAuth` (off, on, or only clients registered in
advance and listed metadata hosts) lets an admin close the flow. It
defaults to on.

## Consent

- Consent is a page of the web app and needs a browser session with a
  recent sign-in (the same 10 minutes as creating an API key), so ADR
  0009's rule holds: what creates access needs a browser session. The
  tool never sees the person's session.
- **The tool is always a service account of the person's own**: an
  existing one, or a new one created on the same page and named after
  the client. It appears as "App of" the person, with that account's
  member role and memberships, and everything it writes is posted as
  the tool, never as the person. The limits of a person's service
  account (`docs/explanation/security.md`) stay as they are, including
  that its scopes are chat only to start with. A person who may not
  create one of their own (`serviceAccountCreation`, guests) cannot
  consent.
- **Per scope.** The page lists what the client asked for (`scope`),
  grouped by area with read and write, as in the key dialog. The person
  can untick any of them. Granted is what was asked, ticked and allowed
  to the tool's account; a scope the client did not ask for is never
  added. Without a `scope` parameter the page starts from the key
  dialog's "act in your conversations" preset.
- **Never through OAuth**: admin scopes (`<tag>:admin-read`,
  `<tag>:admin-write`) and `assistant-confirmation:write` ([Trust rules](../explanation/trust-rules.md)).
  An admin's tool gets admin rights only from a key issued in the
  browser.
- The person may limit the grant of one of their existing accounts to
  channels like a key limited to channels (ADR 0009); a new account reads
  no channel yet, so its grant takes no channel limit.
- **More later.** A call that needs more gets 403 with
  `error="insufficient_scope"` and every scope the operation needs. The
  client sends the person to consent again, which shows only what is
  new.

## Acting for its owner

A tool that sees only its own channels cannot answer "summarise what I
missed". It may read what its owner can read, never write as them, and
only when the owner asked for it:

- **Each time by the owner's yes.** The tool asks Aiyori for the
  owner's reading (`requestOwnerAccess`: the read scopes, all channels
  or listed ones, a line on why; at most 5 waiting and 20 a day per
  grant, since each is mailed). The owner gets a notification and
  decides in the browser (`x-api-key: false`): for this request, until
  the grant ends (with a recent sign-in, like a new API key), or no.
  The yes gives a handle that the tool sends with each call that reads
  for the owner; a call without it has the tool's own access only.
- **Asked in Aiyori.** When the owner mentions the tool or writes to it,
  the message reaches the tool with a request handle bound to that
  message. The tool presents it with `requestOwnerAccess`, so the
  owner's yes is one click on the request they just made. At consent
  the owner may choose that their own message is the yes; the handle
  then reads directly, until the tool answers that message or 15
  minutes have passed.
- A message from anyone else carries no handle, so nothing a teammate
  triggers through the tool reads with its owner's rights.
- With a handle the tool reads with the owner's memberships, limited to
  the read scopes of the grant. It writes as itself, in conversations it
  is a member of. Admin rights are never delegated, and end-to-end
  encrypted channels stay closed: the server cannot read them (ADR
  0006).
- The owner sees and ends a standing delegation with the grant; an
  admin can switch delegation off for the workspace.

## Tokens, lifetime and revocation

- **A grant is a key.** Consent creates one grant: account, client,
  scopes, channels, who consented. Everything ADR 0009 says about a key
  holds for it: it never may more than its account, work it starts keeps
  the grant's id and is checked against its scopes when it runs, and
  disabling the account ends it. A grant is listed with the account's
  keys as a connected app.
- **Opaque tokens, stored as hashes**, looked up on every call like a
  key, so a revocation holds on the next call. No JWT access tokens.
- **Authorization code** 1 minute. **Access token** 1 hour. **Refresh
  token** rotates on every use and names its family:
  `aiyori_ort_<family>.<secret>`, the family a random 128-bit value made
  at the code exchange and stored only as its hash, the secret new on
  every rotation. A grant keeps one record of it for its whole life (rho-kit
  `auth/oauth2/server`, refresh-token families): the current secret, and
  the previous one with its sealed answer for a minute (ADR 0016). The
  previous token used again within that minute, by the same client, gets
  the same answer again, so a retry after a lost response does no harm;
  any other token of the family, at any age, revokes the whole grant,
  since it was copied (RFC 9700 section 4.14.2). An unknown family ends
  nothing, so knowing a grant's id ends no grant. Of two refreshes at
  once, one rotates and the other gets its answer again.
- **The grant expires like a key**: the consent page asks for an end
  date with the key dialog's rule, at most a year and 90 days when left
  empty. Refreshing never moves it.
- **Revocation**: the person where their keys are listed, an admin for
  any account, both also by API (an admin key works, as for keys); the
  client by RFC 7009. Revoking stops the grant's queued work.
- **Announced like a key**: a new grant, scopes added to it and a
  standing delegation are mailed to the account owner's address, as a
  new API key is.

## Audit

Into the audit log (ADR 0011), naming the person, the account, the
`client_id` and the redirect host; never the client's name, which
anyone chooses:

- consent given (scopes and channels) or refused, a service account
  created on the way, scopes added later;
- a client registered in advance, changed or deleted, and by whom;
- the owner's reading asked for, given (for one request or standing) or
  refused;
- a grant ended, and by what: the person, an admin, the client, refresh
  token reuse, the account disabled, expiry;
- every audited action done with a grant names it, where a key's id
  stands today, and the handle when it read for the owner.

A dynamic registration alone is not audited, as no person is behind it;
it is a metric with an alert on a burst.

## Where it lives

- The identity core owns grants, consent and the protocol endpoints, as
  it owns keys; the MCP module only answers with the 401 challenge and
  takes the principal the middleware resolved.
- The protocol half (metadata, registration, code and token exchange,
  rotation, revocation) goes into rho-kit as `auth/oauth2/server`,
  beside `security/apikey`; Aiyori keeps consent, grants, scopes and
  audit.

## Consequences

- One click in a client that speaks the MCP authorization spec,
  2026-07-28 or 2025-11-25. The API key stays for scripts, for clients
  that do not, and for admin rights.
- A second bearer credential to keep in step with keys: every rule of
  ADR 0009 must hold for grants too, best checked by one test suite run
  against both.
- A public registration endpoint, and a consent page that can be phished
  with a borrowed name. The proven host, the warning for clients Aiyori
  cannot confirm, the mail about a new grant and the workspace setting
  are the defence.
- A tool reading for its owner can post what it read, as itself, into
  conversations others see. A standing delegation keeps that possible
  until the grant ends; the owner accepts it with the yes, and the mail
  and the connected apps list show it.
- The web server (`deploy/web/Caddyfile`) routes the two `.well-known`
  documents to the api.
- The web app gets a consent page, the owner's yes and connected apps in
  the key list, in en, de and es; the handbook's "Connect over MCP"
  leads with OAuth.

## Alternatives weighed

- **Keys only (today)**: four steps and a pasted secret per tool.
- **An outside authorization server** (the sign-on provider): not every
  workspace has one, and scopes, service accounts and channel limits
  are Aiyori's.
- **JWT access tokens**: no lookup, but a revoked grant keeps working
  until its token expires.
- **Device authorization grant** (RFC 8628): fits command-line tools,
  but MCP clients do not use it.
- **The tool acting as the person**: messages from the tool would look
  like the person's own, and a misled tool would act with all their
  reach; reading on request covers what that was for.
- **A mention as the yes by default**: the tool holds one bearer token
  for all it does, so a window opened by the owner's message is open to
  every call in it, including one a teammate's text led to.
- **Admin scopes through consent**: one phished consent would hand out
  an admin's rights without the key dialog's friction.
