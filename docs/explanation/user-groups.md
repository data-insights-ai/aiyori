# User groups

Teams want one name to reach each other (`@backend`) and want their
channels to follow the team. Organizations keep teams in an identity
provider: some provision groups over SCIM ([Provisioning over SCIM](../explanation/provisioning.md)), others send only
a groups claim at sign-in.

## Overview

- Groups belong to the groups module (`internal/modules/groups`, ADR
  0018). Chat reads them only through its core port `chat.Groups`.
- Members are people only; an assistant is asked by its own mention
  ([How assistants are built](../explanation/assistants.md#who-pays)).
- A group mention `<@group:group-id>` becomes person mentions of the
  members who may read the channel, under the same cap as a text of
  names. It needs no permission beyond posting.
- `addChannelGroup` adds the current members once. `linkChannelGroup`
  has the channel follow the group: members join and leave with it. An
  owner of a private channel links only a group they manage, because a
  link brings its members into a channel they could not find. For the
  same reason only its creator changes the members of a group managed by
  hand while it is linked to a private channel: an admin adding
  themselves would enter the channel. An admin may still delete or
  unlink the group.
- Chat records, per member, the linked groups they came through. A
  member leaves when the last one goes. A change by hand wins: who was
  added by hand stays, and who was removed or left is not brought back
  by an older membership.
- Linking a group of more than 25 people adds the first 25 at once and the
  rest just after, one by one: every join holds the channel until its
  transaction ends, and posting there would wait for a thousand. Those
  left are events of the groups module, written with the link, so its
  queue finishes them after a crash too.
- Unlinking takes everyone out in its own transaction, however many they
  are and whyever the link goes: access ends before the answer. The writes
  go to the database together, so posting waits only briefly. A round of
  the groups module takes out who is still in a channel through a group it
  follows no more.
- An end-to-end encrypted channel links no group: its owners choose its
  members (ADR 0006). A guest never joins through a group.
- A member change writes an outbox event in its transaction. The groups
  module hears it and tells chat whether the person is in the group now,
  so order and repetition do not matter.
- A group is managed by hand, by SCIM or by a sign-on claim, only one of
  them; a managed group's members change only through its manager. A
  claim is read at each sign-in; Entra's groups overage is not followed
  into Microsoft Graph, and a failed claim does not fail the sign-in.

## Consequences

- A team's channels follow the team without an admin, and a person added
  by hand is never removed by a group.
- Chat stays a core: the event and its queue are the groups module's.

## Alternatives weighed

- **`<@group-id>` like a person**: the parser could not tell groups from
  accounts without a lookup.
- **Group mentions gated like `@channel`**: the cap already bounds them.
- **Groups in chat or identity's core**: groups own data and can be
  switched off.
- **Chat hears the group events**: chat is a core and registers no
  hearing.
- **Events carry the change**: a late or repeated event would undo a
  newer one.
- **Following the overage into Microsoft Graph**: a second credential
  per tenant and a call per sign-in, for what SCIM already gives.
