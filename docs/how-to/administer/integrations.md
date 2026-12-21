# Integrations

Integrations connect Aiyori with other tools. Integrations never reach
addresses inside your network unless you allow them under **Allowed
hosts**.

## Webhooks and slash commands

Since 0.5.0 an incoming webhook, an outgoing webhook and a slash command
are workflows ([Workflows](../use/workflows.md#hear-and-call-outside-systems)):

- An incoming webhook is a workflow with the trigger **When an outside
  system posts to it** and a step that posts.
- An outgoing webhook is a workflow with the trigger **When a message
  is posted** and a **Call an outside system** step.
- A slash command is a workspace workflow with the trigger **When
  started with a command** and a **Call an outside system** step
  ([Workflows](./workflows.md#write-a-workspace-workflow)).

A channel's owners keep its webhooks under **Details → Workflows**,
admins every one under **Administration → Workflows**. Each run is
listed with the workflow; a bearer token, a new URL and a new signing
secret are set there too.

The upgrade to 0.5.0 copied each webhook and registered slash command
into a workflow of the same id. Its URL, token and signing secret stay,
so the tools that post to Aiyori or receive from it need no change. Such
a webhook's URL ends in its token (`?token=…`). A tool that can set a
header sends the token in `X-Aiyori-Token` instead and posts to the URL
without it, so the token stays out of the logs of every proxy on the
way:

```sh
curl -X POST "https://chat.example.org/api/v1/hooks/<webhook id>" \
  -H "X-Aiyori-Token: <token>" \
  -H "Content-Type: application/json" \
  -d '{"markdown": "Deploy of **web** finished"}'
```

A channel's webhook workflow whose trigger has **Allow a name and icon
of its own** on takes `username` and `icon_emoji`, as in Mattermost and Slack, for the
message its **Post a message** step posts; a copied webhook keeps the
setting it had. Its messages still show the **App** mark. An `icon_url` is ignored: Aiyori never
loads an icon from another site.

A message may carry `attachments` as Mattermost and Slack send them
(color, pretext, author, title and link, text, fields, footer); they show
as cards under its text and are found by search. Their images
(`image_url`, `author_icon`, `footer_icon`, `thumb_url`) are ignored for
the same reason. Files to attach go in `files`, each by its `url`.

## Allow an internal host

1. Go to **Administration → Internal hosts**.
2. Enter the **Host and port**, such as `ci.internal:8443`, and choose
   **Allow host**.

Only single sign-on, workspace workflows, workflows an admin owns, the
dictation service and the malware scanner may reach it. The list is the workspace's, so sign-on keeps
it when the integrations are switched off.

## Bring in meeting transcripts

Each Zoom meeting's transcript arrives as a thread in a channel, and an
assistant summarizes it there.

1. Create an app for your workspace at Zoom.
2. Go to **Administration → Meeting tools** and set up Zoom with the app's
   **Client ID**, **Client secret** and **Webhook secret token**.
3. Register the **Redirect URL** and the **Event URL** shown there in the
   Zoom app.
4. A channel owner then opens the channel's **Details → Meetings**,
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
