# Google Workspace

One Google Cloud project connects Aiyori to Google Meet, Calendar, Drive,
Docs, Sheets, Slides and Gmail. Setting it up takes four steps: a script
prepares the project, then you paste what it prints into Google Auth
Platform and Aiyori, and trust the app in the Google Admin console. Aiyori
reads and changes only what each person grants for their own Google
accounts.

You need a Google Workspace super admin and an owner of the Google Cloud
project. Transcripts need Google Workspace Business Standard or higher.
Sign-in with Google is set up under
[Single sign-on](./sign-on.md#google-workspace) and may use the same
project.

## Setup

### 1. Prepare the project

Open the [Cloud Shell](https://shell.cloud.google.com/) (or a shell with
`gcloud`), choose the project with `gcloud config set project <id>`, put
your Aiyori address into the first line and paste the whole block:

```sh
PUBLIC_URL=https://chat.example.org

PROJECT=$(gcloud config get-value project 2>/dev/null)
PROJECT_NUMBER=$(gcloud projects describe "$PROJECT" --format='value(projectNumber)')

gcloud services enable --project="$PROJECT" \
  meet.googleapis.com workspaceevents.googleapis.com pubsub.googleapis.com \
  calendar-json.googleapis.com drive.googleapis.com gmail.googleapis.com \
  docs.googleapis.com sheets.googleapis.com slides.googleapis.com

# Pub/Sub: Google Meet reports transcripts through a topic, pushed to
# Aiyori signed for a service account.
gcloud pubsub topics describe aiyori-events --project="$PROJECT" >/dev/null 2>&1 ||
  gcloud pubsub topics create aiyori-events --project="$PROJECT"
gcloud pubsub topics add-iam-policy-binding aiyori-events --project="$PROJECT" \
  --member="serviceAccount:meet-api-event-push@system.gserviceaccount.com" \
  --role=roles/pubsub.publisher --quiet >/dev/null
PUSH=aiyori-push@$PROJECT.iam.gserviceaccount.com
gcloud iam service-accounts describe "$PUSH" >/dev/null 2>&1 ||
  gcloud iam service-accounts create aiyori-push --project="$PROJECT" --display-name="Aiyori push"
gcloud iam service-accounts add-iam-policy-binding "$PUSH" --project="$PROJECT" \
  --member="serviceAccount:service-$PROJECT_NUMBER@gcp-sa-pubsub.iam.gserviceaccount.com" \
  --role=roles/iam.serviceAccountTokenCreator --quiet >/dev/null
# A second run points the existing subscription at PUBLIC_URL.
if gcloud pubsub subscriptions describe aiyori-events-push --project="$PROJECT" >/dev/null 2>&1; then
  gcloud pubsub subscriptions update aiyori-events-push --project="$PROJECT" \
    --push-endpoint="$PUBLIC_URL/api/v1/meeting-events/google" --push-auth-service-account="$PUSH"
else
  gcloud pubsub subscriptions create aiyori-events-push --project="$PROJECT" \
    --topic=aiyori-events --push-endpoint="$PUBLIC_URL/api/v1/meeting-events/google" \
    --push-auth-service-account="$PUSH" \
    --ack-deadline=60 --message-retention-duration=1d
fi

cat <<DONE

== Google Auth Platform (step 2) ==
Redirect URI: $PUBLIC_URL/connectors/callback
Scopes:
https://www.googleapis.com/auth/meetings.space.created
https://www.googleapis.com/auth/meetings.space.readonly
https://www.googleapis.com/auth/calendar.freebusy
https://www.googleapis.com/auth/calendar.calendarlist.readonly
https://www.googleapis.com/auth/calendar.events.readonly
https://www.googleapis.com/auth/calendar.events
https://www.googleapis.com/auth/drive.readonly
https://www.googleapis.com/auth/drive
https://www.googleapis.com/auth/documents
https://www.googleapis.com/auth/spreadsheets
https://www.googleapis.com/auth/presentations
https://www.googleapis.com/auth/gmail.readonly
https://www.googleapis.com/auth/gmail.compose
https://www.googleapis.com/auth/gmail.send
https://www.googleapis.com/auth/gmail.modify

== Aiyori, Administration -> Google Workspace (step 3) ==
Pub/Sub topic:        projects/$PROJECT/topics/aiyori-events
Push service account: $PUSH
DONE
```

The block may run again: what exists stays, the subscription follows a
changed `PUBLIC_URL`.

### 2. OAuth client

In [Google Auth Platform](https://console.cloud.google.com/auth):

1. **Branding:** app name `Aiyori`, a support email, your domain under
   **Authorized domains**.
2. **Audience:** **Internal**: your organization's accounts use every
   scope without Google's verification. External would need Google's
   app verification and, for Drive and Gmail, a yearly security
   assessment; a person outside your organization connects their own
   Google app instead.
3. **Data access → Add or remove scopes → Manually add scopes:** paste
   the fifteen scopes the script printed, **Add to table**, **Update**,
   **Save**.
4. **Clients → Create client**, type **Web application**, paste the
   printed redirect URI under **Authorized redirect URIs**, **Create**.
   Keep the **Client ID** and **Client secret** open for step 3.

### 3. Aiyori

Open **Administration → Google Workspace**:

1. **OAuth client → Set up the OAuth client:** the client ID and client
   secret from step 2. Save. From now on people connect their Google
   accounts, and `/meet` creates calls. A new secret for the same
   client keeps the accounts; another client disconnects every account
   connected with the old one, and their people connect again.
2. **Transcripts of calls → Set up transcripts:** the Pub/Sub topic and
   the push service account from step 1. Save.
3. **Assistants:** an assistant uses Google with whatever the person
   who asks connected. To keep an assistant away from Google, open it
   under **Administration → Agents** (its owner under
   **Settings → Agents**), choose **Edit**, turn on **Limit the
   connectors it may use** and leave **Google** out.

### 4. Google Admin console

If your organization limits third-party apps, in the
[Google Admin console](https://admin.google.com/): **Security → Access
and data control → API controls → Manage third-party app access →
Configure new app**, search for the OAuth client's Client ID from step 2,
access **Trusted**.

### Each person

Under **Settings → Connectors**, each person adds one or more Google
accounts with **Add Google account**: they tick what Aiyori may use
(their calendar and its events, Drive, documents, mail, drafts, and
whether Aiyori may change events and Drive files, edit documents, send
and label mail) and confirm it at Google. What changes or sends is not
ticked to start with. Calls with `/meet` need none of these and use the first account.
They switch each part off or on per account there, and ask Google for one
an account did not grant. Aiyori reads and changes a person's Google data
only through the accounts they connected.

An account outside your Workspace, such as a person's private Gmail,
connects only through a Google app that person registers themselves
([Your own Google app](../use/own-google-app.md)). Whether people may do
that is the switch **People may use their own Google apps** under
**Administration → AI → Connectors → Google**, on by default.

## When it does not work

| Symptom | Cause |
|---|---|
| `Error 400: redirect_uri_mismatch` | The redirect URI in step 2 differs from the one Aiyori shows. Compare it character by character; a change at Google can take a few minutes. |
| "Access blocked" or "Google hasn't verified this app" | The person used an account outside your organization, the audience is External, or the app is not trusted in the Admin console (step 4). |
| `/meet` refused although a Google account is connected | Google Meet is off for the person's organizational unit (**Apps → Google Workspace → Google Meet**), or the Meet API is not enabled. |
| Google asks for consent on every connect | On purpose: Google issues the lasting grant only with the consent screen. |
| **Settings → Connectors** says **Google is turned off** | An admin turned it off under **Administration → AI → Connectors** (Google, **People may connect Google**). Without the OAuth client entered in Aiyori (step 3), adding an account fails. |
| Everyone's Google accounts are gone, and `/meet` with them | The OAuth client was removed in Aiyori: that disconnects every account connected with it (accounts connected with a person's own app stay), takes `/meet` away and stops the transcripts and their Pub/Sub settings. Enter the client again, then the topic. |
| Everyone's Google accounts are gone, `/meet` still works | The OAuth client was replaced by another client in Aiyori: that disconnects the accounts connected with the old one; `/meet` and the Pub/Sub settings stay. Each person connects their account again under **Settings → Connectors**. |
| Transcripts do not arrive, subscription shows errors | Aiyori answers 401: the push endpoint is not `PUBLIC_URL/api/v1/meeting-events/google`, the subscription has an audience, or another push account than the one in Aiyori. |
| No message reaches the topic | The publisher binding of step 1 is missing, or the topic is in another project than the OAuth client. |
| A second meeting through the same link brought no transcript | On purpose: only the first one does. It counts from the first person who joins, also one who tried the link alone. |
| Only some people's calls bring transcripts | They have not connected again since transcripts were set up, or did not turn on **Transcripts** in the meeting. |

## What each feature does

- **Video calls:** `/meet` creates a call in the person's Google account
  and posts its link. Aiyori sees only calls it created. Google allows 10
  new calls a minute per person.
- **Transcripts:** when a call started with `/meet` in a channel ends,
  its transcript arrives there as a thread by **Google Meet**; an
  assistant in observe mode summarizes it. Only the first meeting held
  through the link brings its transcript, if it is held within 30 days.
  Once everyone has left, whoever meets there again meets for
  themselves: nothing of it reaches the channel. Start a new call with
  `/meet` for the next meeting. Calls in direct conversations bring
  nothing.
- **Calendar:** an assistant answers questions about the asking person's
  calendar: free and busy times, and titles, places and attendees only
  if the person allows **Your events' titles, places and attendees**. With
  **Create, change and delete your events** it also writes events into
  the person's own calendars, and tells the attendees only when asked to.
  It says which account it used.
- **Drive:** files are found and linked from the message field; a link
  shows as a card to readers who may open the file. An assistant reads
  files as the asking person and names every file it read. With
  **Create, rename, move and rewrite your Drive files** it changes the
  person's files; it never deletes or shares one. Nothing of Drive is
  stored.
- **Docs, Sheets and Slides:** with **Read and edit your Docs, Sheets and
  Slides** an assistant reads a document's structure and edits it:
  inserts, replaces and styles text, sets and appends cells, sets a
  shape's text and adds slides.
- **Mail for each person:** an assistant searches and reads the asking
  person's Gmail and puts a draft into it, with what the person allowed
  under **Settings → Connectors**. Only with the person's own **Send mail from your Gmail** it
  sends, and only with **Label, archive and mark your mail** it labels
  and archives; it never deletes a mail and keeps no copy. A person
  creates at most 60 drafts and sends at most 60 mails an hour; each is
  in the audit log, without its text.

Every change an assistant makes asks the person to confirm first, unless
an organization rule under **Administration → AI** runs that tool
without asking. Each change is in the audit log by its ids, never its
content.

API keys and MCP agents use the scopes `calendar:read`,
`calendar:write`, `drive:read`, `drive:write`, `documents:read`,
`documents:write`, `my-mail:read` and `my-mail:write` (own key only).
The operations are in the [API reference](../../reference/api/).
