# Product

Aiyori is a team chat for companies in which AI assistants take part the
way people do. It is for teams that want their conversations, files and
assistants in one place they run themselves, on one server with Docker
Compose or on a Kubernetes cluster. This page states what Aiyori does
today, what is planned and what it leaves out. What each release changed
is in the [changelog](../reference/changelog.md).

## Conversations

- Public and private channels, direct messages, group messages and notes to self.
- End-to-end encrypted private channels with MLS, readable only on the
  members' devices, with a key backup that only the person's passkeys and
  recovery code open ([ADR 0006](../adr/0006-end-to-end-encryption.md)).
  Search on the server, assistants and translation do not reach them.
- Messages in Markdown with threads, reactions, attachments, edit history,
  a priority and a request to acknowledge.
- Mentions of a person, a group, everyone present or everyone in the channel.
- Unread markers, followed threads, pinned messages, saved items and user status.
- Search with filters for channel, author, date, files and threads.
- Link previews, which an admin, a channel's owners or each person can turn
  off for new links.
- Custom emoji, and GIF search through GIPHY once an admin enables it.
- Messages with buttons and forms from webhooks, assistants and
  connectors, built from design-system components only.
- Changes appear live on open screens, the administration and settings
  pages included. Search results follow changes of what they show; new
  matches and the audit log appear when searched or opened again. The
  browser never polls.
- A phone layout with a conversation list, full-screen conversations and a tab bar.

## Time

- An inbox of what needs the person: unread conversations, mentions,
  thread replies, action items, reminders and news from assistants.
- Do not disturb, weekly notification hours, a notification level per
  conversation, mute and keywords.
- Web push while the person is away, and a daily email digest without
  message text.
- Scheduled messages, reminders and drafts synced across devices.

## Integrations

- Incoming and outgoing webhooks, and slash commands that call an outside service.
- Channels shared with another organization that runs Aiyori. Each side
  keeps its own members, permissions, files and audit log.
- Zoom meeting transcripts arrive as a thread, where an assistant summarizes them.
- `/meet` starts a Google Meet call in the person's own account and posts its link as a card.
- Import from a Mattermost bulk export
  ([field reference](../reference/mattermost-import.md)). A run again,
  with the same or a newer export, adds what an earlier run did not
  bring over; it never brings back a message deleted, a reaction or
  acknowledgement withdrawn, or a thread unfollowed here since.
- Outside calls go to public https addresses, and to internal hosts an admin allows.

## Documents and data sets

- A channel's documents, which several people write at once, with
  comments and versions; a channel can show one first to who joins
  ([Documents](../how-to/use/documents.md)). In an end-to-end encrypted
  conversation only its members' devices read them, and of live data they
  show only its polls; it has no data sets and no workflows.
- Live data in a document: entries of the record, polls, answers from
  messages, data sets and a digest of the channel, each reader seeing
  only what they may read.
- Data sets, small tables of a channel that workflows and programs fill,
  shown as tables, numbers and charts. Each says who sees its rows
  ([Data sets](../how-to/use/data-sets.md)).

## Workflows

- A channel's workflows, and a person's own, start on a schedule, a
  message, a new member, a webhook, a form's answer, a closed poll, a
  change of the record or of a document, when the channel gets quiet, or,
  in a channel, a command ([Workflows](../how-to/use/workflows.md)).
- Their steps post, ask named people, run a poll or an assistant, write
  to the channel's record, a document or a data set, set reminders, call
  outside systems and connectors, wait, branch, run side by side, repeat
  and start another workflow.
- An assistant may propose a workflow; its person checks and enables it.
- A workflow acts as its own account, within the rights of the person it
  acts for, and keeps a history of its runs.
- Admins set a policy with limits, and write workspace workflows that
  run in every channel with a label
  ([ADR 0037](../adr/0037-workflows.md)).

## AI assistants

An assistant is a user. An organization can run several assistants, and
every person can have their own, each with its own model, instructions and
tasks. Assistants act in three ways:

| Trigger | Visible to | Reads | Paid by |
|---|---|---|---|
| A mention (`@assistant …`) | the channel | the thread or channel it was mentioned in | the channel side of the billing policy |
| Observe mode, set per channel | the channel | every message of that channel | the channel side of the billing policy |
| A slash command (`/catchup`, `/summarize 24h`, `/ask …`, `/decisions`) or a personal task | only the person | only what that person may read | the personal side of the billing policy |

Assistants and workflows write a channel's decisions, open questions and
action items into its record. Where the channel acts (the default), an
entry counts at once, marked as automation's, and a person confirms,
edits or removes it; where it proposes, or when the entry carries a link
or mention no member wrote, it waits until a person confirms it.

- Questions to the whole workspace, answered only from what every reader
  of the answer may read, with links to the sources.
- Long work shown step by step in its thread, which a person can cancel or take over.
- Templates that set up an assistant with its channels, workflows,
  documents and data sets in one step
  ([Set up an assistant from a template](../how-to/use/assistants.md#set-up-an-assistant-from-a-template)).
- Rules per channel that start an assistant on a message, a file or a new member.
- Translation of a message or thread for one reader, marked as machine translated.
- A comparison of two versions of an assistant on saved questions.
- Hand-offs to outside agents over A2A, each call confirmed by a person.
  Outside agents reach an assistant over A2A and AG-UI.

The billing policy decides which key pays each side: one organization
key, a channel's own key, each person's own key, or a mix.
[AI assistants for admins](assistants-for-admins.md) describes keys, limits and the safety rules.

Every function of the web app is in the public API and on the MCP
endpoint, so external agents work in Aiyori with the permissions of
their API key.

## Enterprise

- Sign-in with passkeys or single sign-on (OpenID Connect, SAML 2.0).
- People and groups provisioned over SCIM, and channels that follow a group.
- Guest accounts limited to the channels they are invited to.
- Audit log, retention policies, a person's data export and account deletion.
- Legal holds and a signed eDiscovery export
  ([Legal holds and eDiscovery](../explanation/legal-holds.md)).
- English, German and Spanish. The web app meets WCAG 2.2 AA.

## Operation

- Signed images for amd64 and arm64 ([ADR 0021](../adr/0021-kubernetes.md)).
- Skills' scripts and the assistants' browser run in sandboxes.
- A demo mode: each visitor gets an account that is erased when the
  visit ends, and assistants answer by script without an AI key. No
  public demo instance is planned.

## License

Aiyori is source-available under the PolyForm Internal Use License: an
organization may use, modify and self-host it for itself; running it for
others needs a commercial license. Customers, partners or guests with
accounts in a workspace an organization runs for its own business are
part of that organization's own use. Operating, hosting, installing or
reselling Aiyori for another organization needs a commercial license
from datAInsights GmbH ([ADR 0025](../adr/0025-licensing.md)).

## Postponed and not planned

- Calls and huddles are postponed to a later major version, as plugins.
- Federation with other chat systems is not planned.
- Apps in the App Store or on Google Play are not planned. Aiyori
  installs from the browser. On iPhone and iPad it must be added to the
  Home Screen to receive push.

Reasons are in `BACKLOG.md`.
