# Guests

Contractors and customers need a few channels for a few months and
nothing else. Many chat queries let everyone read public channels in
their SQL; a filter after the query would still leak a public channel
through a count, a page boundary or a search ranking.

## Overview

A role `guest` beside `admin` and `member`. An admin invites a guest
from a browser session to 1 to 20 channels the admin reads (no direct
conversations), ending 1 to 365 days ahead (90 by default). Past the
end its sessions, keys and scheduled work stop authenticating, realtime
ends at the next refresh, and a sweep disables it (audited as
`guest_expired`). An admin moves the end from a session. A guest may
become a member, never the reverse (409). A guest joins no default
channel and no group, so in an announcement channel it posts only when
named a poster. Only an admin adds it to a channel, the channel's
owners and admins remove it.

Four layers enforce it, each with its own test:

| Layer | Rule |
|---|---|
| Operations | only operations marked `x-guests: true` are open; the scopes middleware answers 403 to the rest; MCP lists only open tools |
| Chat queries | every query that reads public channels takes `public_reads`, false for a guest reader or an audience with a guest |
| People | a guest sees and messages only co-members; a mention or `@here` reaches it only in its channels; an assistant where a guest is reads only what the guest may, offers only the channel's connectors and resolves only members |
| Realtime | only its channels' topics; joining or a role change reconnects it |

Open: own account and settings, its channels with their documents and record (in the app,
also in a live block, only the entries in effect, without what waits or
its foreign input), search, notifications,
inbox, drafts, reminders, custom emoji, the realtime token. Closed:
public channels, creating channels, groups, the directory, availability,
admin operations, API keys, personal assistants, integrations,
connectors, imports. The web app hides what the server refuses and
marks guests with a "Guest" badge and above a channel's messages.

## Consequences

A new query that reads public channels must take `public_reads`; a new
operation is closed to guests until it declares `x-guests`.

## Alternatives weighed

- **Filtering after the query**: leaks through counts and rankings.
- **A list of closed operations**: new operations would start open.
- **Channel-limited API keys** (ADR 0009): a person needs the web app,
  a passkey and notifications.
- **A shared channel per partner** ([Shared channels and link previews](../explanation/shared-channels.md)): needs an Aiyori on the
  other side.
