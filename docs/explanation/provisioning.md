# Provisioning over SCIM

Without provisioning, people from an identity provider (Okta, Entra ID)
are invited and removed by hand, and a leaver keeps their account. Both
provision over SCIM 2.0 with a bearer token, a credential that creates
and removes access (ADR 0009).

## Overview

- **One connection per sign-on provider** ([Single sign-on](../explanation/sign-on.md)).
  `createScimConnection` makes a service account `SCIM: <provider>` with
  a key (`scim:read`, `scim:write`, at most one year) shown once;
  `rotateScimToken` replaces it. Both need an admin's browser session;
  `deleteScimConnection` also works with an admin key.
  `identity.provisioning_accounts` binds the account to the provider and
  holds the last request and refusal.
- **Only that key provisions**: `/api/v1/scim/v2` (`x-access: key`)
  answers 403 to anyone else, admins included, under the per-key rate
  limit.
- **Identity decides.** The scim module speaks the protocol; identity's
  `provisioning` changes accounts. A created person is a member linked
  by `externalId` (Okta's user id, Entra's object id), so they sign in
  without an invitation; `identity.managed_accounts` marks them, and
  their name and address change only through the provider (409).
- An existing account with the address is 409 until an admin adopts it
  (`adoptScimAccount`, fresh session). An admin's or a compliance
  account is never adopted (409), as no admin recovers one: whoever
  holds the subject at the provider would sign in as it. An admin makes
  it a member first and gives the role back afterwards; both are
  audited.
- **A new `externalId` moves the link**, so whoever signs in as the new
  subject is the account. For an admin or a compliance account it is
  409. Any other account's sessions and keys end, audited as
  `scim.user_relinked` with both subjects, also when an admin adopts it
  again under a new id.
- **A new address** of an admin or a compliance account is 409 too: its
  security notices go there. An admin makes it a member first. Any other
  account's old address is told.
- **Each new link is mailed** to the person, as every new way in is.
- `active: false` and DELETE disable the account and end its sessions
  and keys. Refused are only the last admin, an emergency account while
  the workspace is SSO only, and a request that cannot be read. Whatever
  else comes with `active: false` for an existing account does not stop
  it: its `externalId` is ignored, also a missing one, and a new one is
  left for a request that keeps the account active; the address stays
  when `userName` is missing, no e-mail address or another account's, and
  for an admin or a compliance account.
  DELETE also hides it until a later create and takes it out of the
  provider's groups in the same transaction, so whoever gets the address
  next does not start in them. `active: true` enables only
  an account the provider disabled and no admin enabled or disabled by
  hand since. Erasure stays an admin's (ADR 0016).
- **Locks** as in `internal/identity/README.md`: sign-on rules, admins
  when disabling (the last admin stays), the account
  (`waysin.Of`). An emergency account is refused while the
  workspace is SSO only.
- **Groups** from the provider are user groups ([User groups](../explanation/user-groups.md)) marked
  `groups.groups.managed_by`, changed only through SCIM, with only its
  managed accounts as members. The provider reads and changes those
  members, disabled ones too, so someone deactivated for a
  while is in their groups again afterwards; the directory shows the
  enabled ones. The service account's key operations answer 409.
- **A PATCH** of a group or an account reads and writes under its lock,
  so two at once both hold.
- Removing the provider removes its links, marks and connection and
  disables its service account.

## Consequences

- Okta's and Entra's recorded requests in
  `internal/modules/scim/scimtest/testdata` run in memory and on
  PostgreSQL.
- A leaked token cannot create admins, take over an admin's or a
  compliance account by moving its link or its address, change
  emergency accounts under SSO only or disable the last admin, and
  expires within a year.
- Bulk, sorting, ETags and `/Me` are not offered.
