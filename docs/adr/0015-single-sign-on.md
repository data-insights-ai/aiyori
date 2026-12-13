# 0015 Single sign-on

## Context

Organisations with an identity provider want to sign in with it.
Aiyori keeps its own sessions (ADR 0008).

## Decision

### Providers

Several providers, each with kind, issuer, client, secret and sign-up
domains. Adding and changing one needs a browser session; listing and
removing works with an admin key.

| Kind | Issuer | Address vouched for by |
|---|---|---|
| `oidc` | any with discovery | `email_verified` |
| `google` | `https://accounts.google.com` | `email_verified` and `hd` in the provider's domains |
| `entra` | one tenant GUID (`tid` must match; `common`, `organizations`, `consumers`, domain names refused) | `xms_edov`, never `preferred_username` |
| `saml` | the IdP's entity ID | the admin's `verifiesAddresses` (off by default, never for Entra) |

An `oidc` provider at a Google or Microsoft issuer is refused. Kind,
tenant and issuer cannot change while a provider has links (409).
Secrets and SAML signing keys are envelope-encrypted under
`SECRETS_KEK`, never returned, logged or audited. Provider calls go
through the egress client (ADR 0013).

### OpenID Connect

rho-kit's `auth/oauth2.Flow`: code flow with PKCE (S256), state and
nonce. A per-state `__Host-` binding cookie (SameSite=Lax) stops login
CSRF; the state is single-use, 10 minutes in Redis. Mix-up is refused
by redirect URI, configured issuer and RFC 9207 `iss`. Entra's subject
is the `oid`, which SAML's NameID and SCIM's `externalId` also name.

### SAML 2.0

rho-kit's `auth/saml.Flow` (gosaml2); a signing key (RSA 3072, ten
years) per provider; metadata pasted or fetched daily over https, and
refused if it names another entity ID.

- Only Aiyori starts a sign-in (signed AuthnRequest, ID bound by a
  `__Host-` cookie for 10 minutes); unsolicited answers (which cannot
  be bound to the browser) and answers to another provider's ACS are
  refused.
- The ACS takes exactly one assertion, signed itself (SHA-256, RSA 2048
  or P-256 and up), refuses signature-wrapping shapes, checks
  Destination, Recipient, Audience, InResponseTo and bearer confirmation
  with 2 minutes of skew and an IssueInstant at most 5 minutes old,
  and uses each assertion ID once; 60 answers a minute per client
  address.
- No encrypted assertions (RSA PKCS#1 v1.5 and more XML parsing for no
  gain on TLS), no single logout.

### Accounts

- A person is found by provider and subject only, never by address. An
  issuer already used by the other protocol is refused (409). A disabled
  account cannot sign in.
- A link comes from an invitation or a signed-in person.
- **Sign-up on first sign-in** (off by default): an unknown subject with
  a vouched address in the provider's domains gets a member account; an
  unvouched one is refused as `unverified`.
- An existing address is never linked, except a member account with no
  passkey and no link (an import), taken over once, audited; never an
  admin's or a disabled account.

### Sessions and logout

- A sign-on session stores its provider, link and hashed `sid`.
  Removing a link or provider ends its sessions in the same transaction,
  audited, and disconnects them from realtime.
- **Back-channel logout** for `oidc` providers: the token comes in the
  form body only and is checked for signature, issuer, audience,
  expiry, `iat` within 5 minutes, the logout event and `sid` or `sub`;
  its `jti` is used once; otherwise 400. It ends only this provider's
  sessions.
- The logout route takes no session or Origin. It allows 120 calls a
  minute per provider and address before verification and 120 verified
  tokens a minute per provider after. An unknown key with keys fetched
  under a minute ago gets 503 with `Retry-After`. Verified tokens and
  refusals as `invalid`, `replayed` or `rate_limited` are audited;
  refusals before verification are not.

### SSO only

A workspace rule leaves single sign-on as the only way in, except for
one or two **emergency accounts** (admins with a passkey) and guests.

- Turning it on, in one transaction, deletes everyone else's passkeys
  and their sessions and revokes pending invitations except guests' and
  the operator's.
- While on, only guests are invited and the last enabled emergency
  account with a passkey cannot be removed. A member cannot remove
  their last link. Leaving the emergency list or the guests removes
  one's passkeys and sessions. Service accounts and API keys stay.
- `aiyori invite` restores an emergency account.
- Locks follow `internal/identity/README.md` ("Lock order").

## Consequences

- Redis holds a pending sign-in for 10 minutes and a `jti` for 6;
  losing them costs a retry or allows a replay within 5 minutes.
- A provider is trusted with every linked account and, through its
  domains, with new and imported ones.
- A SAML signing key cannot be rotated; a new key needs a new provider.
- Without `xms_edov`, nobody signs up through Entra.

## Alternatives

- **Front-channel logout**: needs the cookie in a cross-site frame.
- **rho-kit `app/oidc`**: one provider fixed at start.
- **Linking by verified address**: any provider could take over an
  account.
- **Multi-tenant Entra**: any tenant's people would reach the sign-in.
- **crewjam/saml**: fixed some 17 advisories at once; gosaml2 is
  smaller.
- **Secrets derived from a key**: a provider chooses its secret.
