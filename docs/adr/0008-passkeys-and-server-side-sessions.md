# 0008 Passkeys and server-side sessions

## Decision

- **Passkeys.** People sign in with discoverable passkeys (WebAuthn,
  user verification required, go-webauthn); Aiyori stores no password.
  The relying party is the host of `PUBLIC_URL`, so a phishing origin
  fails. A signature counter that did not grow means a cloned key and is
  refused; synced passkeys report 0. Single sign-on comes beside
  passkeys ([Single sign-on](../explanation/sign-on.md)).
- **Invitations** create accounts (or sign-up domains, [Single sign-on](../explanation/sign-on.md)): a
  one-time link valid 24 hours, token after `#`, stored as its SHA-256
  hash. An invitation for an existing account adds a passkey; it must
  name the account's current role and changes none. An admin's goes by
  mail, never shown to the admin. An admin recovers only a member with a
  confirmed address; every other account, and the first admin, through
  `aiyori invite` on the host.
- A new passkey, API key or sign-on link is mailed to the account from
  the change's transaction, audited if it fails.
- **Recent sign-in** (within 10 minutes, `sessions.authenticated_at`)
  guards creating an API key, changing a role, inviting an admin or a
  compliance account, the emergency accounts, linking a sign-on, the
  sign-on providers, rules and provisioning, and deleting one's own
  account. A passkey proves it; a sign-on only with `fresh` (OIDC
  `prompt=login`, `max_age=0`, `auth_time` checked; SAML `ForceAuthn`,
  `AuthnInstant` checked).
- **Session**: a random 256-bit token in `__Host-aiyori_session`
  (Secure, HttpOnly, SameSite=Strict, Path=/); the database keeps its
  hash, User-Agent and last use. It ends after 30 days, 7 idle days,
  sign-out or revocation.
- Every changing request must carry the Origin of `PUBLIC_URL`, which
  also stops login forgery. The sign-on callback relies on its state
  cookie and single-use state ([Single sign-on](../explanation/sign-on.md)).
- **Ceremonies** live in Redis for 5 minutes, read once (`GETDEL`).

## Alternatives

- **rho-kit's signed session cookie**: cannot list or revoke one
  device's session.
- **Passwords with a second factor**: a credential to leak, phishable
  unless the factor is WebAuthn.
- **Only SSO**: needs an identity provider everywhere.
