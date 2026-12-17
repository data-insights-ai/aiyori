# Integrations

Integrations connect Aiyori with other tools. Integrations never reach
addresses inside your network unless you allow them under **Allowed
hosts**.

A slash command and an outgoing webhook are each a trigger on an agent
of their own: the account that posts their answers, which has no
runtime of its own and is never asked any other way. Every call of a
command and every message an outgoing webhook sends is a call of that
agent in the log under **Administration → Agents**
([Agents](./agents.md#read-the-log)), with who asked and where, and how
it ended. Neither is counted against the agents' caps, and what your
service receives is the same as before. A message that comes from a
chain of agents three deep sets off no outgoing webhook, and an agent
that deep in a conversation calls no command there.

## Add a slash command

People call one of your services by typing `/name`.

1. Go to **Administration → Slash commands** and choose **Register a slash
   command**.
2. Enter the **Name** people type, a **Description** and the **URL** of
   your service.
3. Under **Who sees the answer**, choose **Everyone in the channel** or
   **Only the caller**.
4. Choose **Register command**.
5. Copy the **Signing secret** now; it is shown only once. Your service
   uses it to check that requests come from Aiyori.

A service that accepts a request only with `Authorization: Bearer <key>`
gets its key in **Bearer token (optional)**, here and when you open the
command, the channel's outgoing webhook or its incoming one's action URL.
Aiyori sends it beside the signature and never shows it again; a new URL
needs it again, or **Remove the bearer token**. The token of a webhook
an admin set up is changed only by an admin, as its secret is.

## Add a webhook to a channel

Channel owners and admins do this in the channel.

1. Open the channel's **Details → Integrations** and choose **New
   webhook**.
2. Choose the **Kind**: **Incoming** (another tool posts here) or
   **Outgoing** (this channel's messages go to a URL).
3. Enter a **Name** and, for an outgoing webhook, the **URL** and any
   **Trigger words**.
4. Choose **Create webhook**.
5. Copy the **Webhook URL** or the **Signing secret** now; it is shown
   only once.

The webhook URL ends in its token (`?token=…`). A tool that can set a
header sends the token in `X-Aiyori-Token` instead and posts to the URL
without it, so the token stays out of the logs of every proxy on the
way:

```sh
curl -X POST "https://chat.example.org/api/v1/hooks/<webhook id>" \
  -H "X-Aiyori-Token: <token>" \
  -H "Content-Type: application/json" \
  -d '{"markdown": "Deploy of **web** finished"}'
```

Replacing the secret gives an incoming webhook a new token and URL; the
old ones stop working at once.

To let an incoming webhook post under a name and emoji of its own, open
it and turn on **Allow a name and icon of its own**. Its messages may then
set `username` and `icon_emoji`, as in Mattermost and Slack; they still
show the **App** mark. An `icon_url` is ignored: Aiyori never loads an
icon from another site.

A message may carry `attachments` as Mattermost and Slack send them
(color, pretext, author, title and link, text, fields, footer); they show
as cards under its text and are found by search. Their images
(`image_url`, `author_icon`, `footer_icon`, `thumb_url`) are ignored for
the same reason. Files to attach go in `files`, each by its `url`.

A webhook a channel owner created acts on that person's access. When
their account is disabled or they leave the channel, the webhook pauses
(at once, or within 15 minutes for a change Aiyori missed, such as one
from before the upgrade that brought pausing): it sends nothing and refuses posts, and the channel's other owners get a
notification. An owner or an admin opens it and chooses **Resume
webhook**; from then on it acts on their access. A webhook an admin
created or set the URL of belongs to the workspace and does not pause.
Nor does one whose creator is an admin, such as an admin who resumed
it: an admin manages every channel's webhooks, so it keeps working when
they leave the channel, until their account is disabled.

## Allow an internal host

1. Go to **Administration → Internal hosts**.
2. Enter the **Host and port**, such as `ci.internal:8443`, and choose
   **Allow host**.

Only single sign-on and the webhooks, commands, dictation service and
malware scanner an admin set up may reach it. The list is the workspace's, so sign-on keeps
it when the integrations are switched off.

## Bring in meeting transcripts

Each Zoom meeting's transcript arrives as a thread in a channel, and an
assistant summarizes it there.

1. Create an app for your workspace at Zoom.
2. Go to **Administration → Meeting tools** and set up Zoom with the app's
   **Client ID**, **Client secret** and **Webhook secret token**.
3. Register the **Redirect URL** and the **Event URL** shown there in the
   Zoom app.
4. A channel owner then opens the channel's **Details → Integrations**,
   chooses **Connect a meeting tool**, picks the **Assistant that
   summarizes** and chooses **Sign in and connect**.

## Set up video calls with Google Meet

People start a Google Meet call from a conversation with `/meet`, in their
own Google account. Set it up on the page [Google Workspace](./google-workspace.md#setup).

## Turn on GIF search

1. Get an API key from GIPHY.
2. Go to **Administration → GIF search** and enter the **GIPHY API key**.
3. Tick **Turn on GIF search** and choose **Save GIF search**.

GIPHY sees only the search words, never who searches or reads.

## Choose how dictation works

The microphone in the message field turns speech into text. Go to
**Administration → Dictation**, choose **Edit** and one of:

- **Browser** (a new workspace's): the browser's own speech
  recognition. It costs nothing and needs no setup. The audio goes to the
  browser maker, not through Aiyori: Chrome sends it to Google, Edge to
  Microsoft, Safari to Apple. Firefox has none; its users see no
  microphone.
- **Service**: the browser records, and Aiyori sends the recording to a
  speech-to-text service with the OpenAI transcription API (`POST
  {address}/audio/transcriptions`), such as OpenAI's, Mistral's or
  Groq's, or a server of your own (whisper.cpp, faster-whisper). Enter
  its **Service address** (such as `https://api.openai.com/v1`), the
  **Model** (such as `whisper-1`) and, if it needs one, the **API key**.
  The key is stored encrypted and never shown again; a new address drops
  it. A server on your own network must be an
  [allowed host](#allow-an-internal-host) first. The service receives the
  recording and the language, never who speaks; Aiyori keeps neither the
  recording nor the text. Guests cannot use it, as it costs the
  organization; they dictate in the browser only. People who are no
  admins see the service's host name, never its address or model. A
  recording is up to two minutes long (the server checks only its size,
  4 MiB), and each person sends at most 20 a minute.
- **Off**: no microphone.

Choose **Save dictation**. Every open message field follows at once.
End-to-end encrypted channels never offer dictation. The change goes to
the audit log, without the key. How long Aiyori waits for the service
is `DICTATION_TIMEOUT` ([Configuration](../../reference/configuration.md)).

## Share a channel with another organization

The other organization must run its own Aiyori.

1. In the channel's **Details → About**, under **Settings**, choose
   **Invite an organization**.
2. Send the address and the code shown to the other organization's admin.
   They enter both under **Join a shared channel** in one of their
   channels, within seven days.

Messages, replies, edits and deletions then go both ways. Each side keeps
its own members, files, rules and audit log. **Stop sharing** ends it.
