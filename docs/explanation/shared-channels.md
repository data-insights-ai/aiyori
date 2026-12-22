# Shared channels and link previews

Two organizations that work together want one conversation, each
keeping its own people, permissions, retention and audit log. Each
Aiyori is one organization, so a shared channel links two instances.

A link preview tells readers what is behind a pasted link. Fetching a
URL an author chose is the same request forgery risk as an outgoing
webhook (ADR 0013).

## Shared channels

- A channel is shared with one other instance, connected by a one-time
  invitation code that an admin creates and the other side's admin
  enters. When one side cannot store the connection, it tells the other
  and sharing ends on both; a new code connects them. Should the inviting
  side's answer get lost on the way, only that side is connected: its
  deliveries fail, which the channel's settings show, until an admin
  there stops sharing and makes a new code. A direct or end-to-end
  encrypted conversation is never shared.
- Every event is signed with the share's secret, as webhooks are, and
  taken once.
- Each side posts the other's messages as the share's service account,
  a member of that channel only, through chat's normal checks.
- Only a message's text, author name, thread and deletion cross.
  Files, reactions, assistants and each side's edit windows stay on
  their side. Mentions cross as plain text, so the other side mentions
  nobody here.
- The other side keeps this side's authors' names under its own
  retention; deleting an account here asks it to remove the name (ADR
  0016).

## Link previews

- The api fetches previews of a message's https links through the
  egress client (ADR 0013), never in an encrypted channel. The
  workspace, a channel's owners and the author can each turn them off;
  a message posted while they are off never gets previews.
- A fetch can use up a single-use link, so links that look like they
  carry a token are skipped: a query parameter whose name contains
  token, sig, code, key, secret or auth (and a few more), or a path
  segment, query value or dot-separated part of one that is a long run
  of letters and digits once encoding characters are left out. The
  title in an article's address is no such run when the address shows
  that it is one: a date in the path, the ending `.html` or `.htm`, a
  folder such as `blog`, `news`, `wiki` or `docs`, or a year in the
  title. An address that names an action (confirm, reset, invite, claim,
  cancel, also in German and Spanish) is never taken for an article's. A
  link in backticks is never fetched.
- Only the title, description and site name are kept, as plain text. No
  image is fetched: it would be a second fetch of a URL the page chose,
  and a tracking pixel in browsers.
- A preview is part of its message: only its readers see it, and it
  goes with it.

## Consequences

- Each instance reaches internet addresses its people type in; an
  allow-list firewall turns previews off in effect.
- A shared channel's history before the share stays on its side, also
  when a message of it is edited or deleted, or an answer in it changes,
  later. 0.5.0 and older sent such a message once it was edited; the
  other side has it, so its later edits and its deletion still reach it.
- A compromised other instance can post into the shared channel as its
  service account and nothing else.
- A partner older than 0.2.0, or a modified one, may still fetch
  previews of links the sending side turned previews off for.

## Alternatives weighed

- **Guest accounts** ([Guests](../explanation/guests.md)) for a whole organization: their
  organization could not remove their access or data.
- **Matrix federation or Slack Connect's model**: far more than one
  channel between two organizations needs.
- **Images in previews, proxied by the api**: the cost and risk above
  for a small gain.
- **Fetching previews in the browser**: every reader's address would go
  to the linked site.
