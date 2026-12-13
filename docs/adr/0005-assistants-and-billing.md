# 0005 Assistants and billing

## Context

Assistants answer with AI models that cost money per call. An
enterprise wants one bill; a team or a person may bring their own key.
A private question must not end up in a channel's history.

## Decision

- An assistant is a user of kind `assistant`, owned by the organization
  or a person, and goes through the same services and checks as a
  person ([How assistants are built](../explanation/assistants.md)).
- **The trigger decides** who sees the result and which side pays:

  | Trigger | Result | Pays |
  |---|---|---|
  | mention, observe mode, event rule in a channel | a message | channel side |
  | mention in a direct conversation of several people | a message | channel side; under `channel_and_user` the person |
  | a direct conversation of one person and one assistant | a message | personal side |
  | slash command, translation, draft revision, a person's task | private | personal side |

  Personal questions are slash commands, never stored as a message. An
  assistant mentioned in a direct conversation of people answers there
  but never joins it.
- **The billing policy** maps the sides to keys: `organization`,
  `channel_and_user` or `mixed`. Keys belong to the organization, a
  channel or a person, one per provider; the key of the model's provider
  pays, and no other model answers in its place (`wrongProvider`).
- **Keys are sealed to the work role.** Provider keys and the remote
  connectors' tokens are write-only and envelope-encrypted with HPKE
  (X25519) under the AI keys' pair: the api, which stores them, holds
  only the public key and opens none; the work role, which alone calls
  providers and remote connectors, holds the private key. It also
  revokes a deleted connection's tokens, in a job the api enqueues. A
  remote token's seal is bound to where the work role sends it (issuer,
  token and revocation endpoints, client, resource), so the api, which
  writes connections and jobs, cannot have one sent elsewhere; tokens
  sealed before are bound by the work role while their row still names
  the endpoints the upgrade found, with the api stopped. The
  tokens the api uses itself, of built-in connectors and meeting feeds,
  are under `SECRETS_KEK`, which the work role does not hold. X25519 is
  not post-quantum; X-Wing replaces it once `openssl` makes its keys.
- Only an admin turns on observe mode, as it sends every message to a
  provider and spends the channel side's money.
- **Limits** are US dollars per key and month, with a default per person
  on organization keys, plus run caps per hour. A call checks the spend
  so far and settles its cost after, so concurrent answers pass a limit
  by at most their own cost. A model without a known price is refused
  while a limit applies.

## Alternatives

- **Every use on the caller's key**: no single bill.
- **Every use on one organization key**: no team, personal or channel
  budget.
- **Mention-only with one's own assistant**: its name in every message.
- **An assistant joins a people's conversation when asked**: it would
  read every later message.
- **Channel side for group conversations under every policy**: under
  `channel_and_user` they have no channel key.
- **Observe mode for channel owners**: spends money that may be the
  organization's.
- **Observe runs billed to the author**: the author did not ask.
- **Personal questions as private mentions**: the message would be in
  the channel's history.
- **Draft revision in the browser**: the browser holds no provider key.
- **Another provider's model answers**: hides a misconfiguration and
  changes cost and quality.
- **Reserving the worst case before a call**: refuses calls a nearly
  full budget could pay.
- **Keys only in the environment**: each key would need an operator and
  a restart.
- **One symmetric key for the api and the work role**: a compromised api
  would open every provider key.
- **The api asks the work role for each key it needs**: the api needs
  none of them.
