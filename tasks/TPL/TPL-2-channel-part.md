---
id: TPL-2
title: The template's channel part with members, labels and guests
status: open
depends: [TPL-10, WF-5]
---

docs/explanation/templates.md, "Applying": a `channel` part creates a public or private
channel with a name, topic, labels (WF-5), members and invited guests,
first, so the other parts name it as their place. A guest invitation
creates access, so it is part of applying only in an admin's browser
session.

Done when:

- The part creates the channel through `createChannel` and its members
  through `addChannelMember`, with the applier's right to create that
  kind of channel and to add each member; other parts may name it as
  their place.
- With an admin in a browser session, guests of an `addresses`
  parameter are invited through the existing guest invitation limited
  to that channel (docs/explanation/guests.md), last, after every other part succeeded.
  Applied by anyone else or with an API key, the channel is created
  without them, and the preview and the answer list the addresses for
  an admin.
- The preview lists the channel, its members and each invitation.
- `templates.applied` keeps the invitations' ids, never the addresses.
- Unit tests: an API key applies without invitations; a failing later
  part undoes the channel and sends no invitation.
