# Your own Google app

Your organization's Google app connects only the accounts of its own
Google Workspace. To connect another account, such as a private Gmail or
a Workspace of your own, register a Google app for it once and add it
under **Settings → Connectors → Your own Google apps**. You need no
Google verification and no security assessment for it.

The section shows only while an admin lets people use their own apps
(**Administration → AI → Connectors → Google**, **People may use their own
Google apps**, on by default).

## Choose the case

| Your account | App audience | What you get |
|---|---|---|
| A Google Workspace of your own (a company or freelancer domain) | **Internal** | No warning, no user limit; access does not lapse. |
| A private Gmail (`@gmail.com`) | **External**, published to **In production**, left unverified | Google warns once that the app is not verified, at most 100 users may use it (you are one), and access does not lapse. |

Leave an External app in **In production**. In **Testing**, Google ends
its access after 7 days and you would have to connect again every week.

## Register the app at Google

Sign in to the [Google Cloud console](https://console.cloud.google.com/)
with the account you want to connect (for a Workspace, as one of its
admins).

1. Create a project: **Select a project → New project**, any name.
2. Enable the APIs of what you want Aiyori to use: **APIs & Services →
   Library**, then **Google Calendar API**, **Google Drive API**,
   **Gmail API**, **Google Docs API**, **Google Sheets API**, **Google
   Slides API** and **Google Meet API**, each **Enable**.
3. Open [Google Auth Platform](https://console.cloud.google.com/auth):
   - **Branding**: an app name (for example `Aiyori for me`) and your
     address as the support email.
   - **Audience**: **Internal** for a Workspace of your own. For a
     private Gmail choose **External**, then **Publish app** and confirm,
     so its status is **In production**. Do not submit it for
     verification.
   - **Data access → Add or remove scopes → Manually add scopes**: paste
     the scopes of what you want Aiyori to use, **Add to table**,
     **Update**, **Save**:

     ```text
     https://www.googleapis.com/auth/meetings.space.created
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
     ```

   - **Clients → Create client**, type **Web application**. Under
     **Authorized redirect URIs** add the redirect URI that Aiyori shows
     in **Add app** (it ends in `/connectors/callback`), then **Create**.
     Keep the **Client ID** and **Client secret** open.

## Add it in Aiyori

1. Go to **Settings → Connectors**. Under **Your own Google apps**,
   choose **Add app**.
2. Enter the **Client ID** and the **Client secret**, then **Save**.
   Aiyori stores the secret encrypted and never shows it again.
3. Choose **Add Google account**, tick what Aiyori may use, choose your
   app under **Google app** and **Continue to Google**.
4. Sign in with the account. For a private Gmail, Google says it has not
   verified the app: choose **Advanced**, then **Go to … (unsafe)**. It
   is your own app, so you are the developer it warns you about.
5. Confirm the accesses. The account appears under your Google accounts
   and works like any other.

## Change or remove it

- **Replace secret**: after you made a new secret for the client at
  Google (**Clients → your client → Add secret**), enter it here, then
  delete the old one at Google.
- **Remove**: disconnect the accounts that use the app first; Aiyori
  revokes their access at Google. Then remove the app, which deletes its
  secret.

## When it does not work

| Symptom | Cause |
|---|---|
| `Error 400: redirect_uri_mismatch` | The redirect URI at Google differs from the one **Add app** shows. Copy it again; a change at Google can take a few minutes. |
| `Error 403: access_denied` | The External app is in **Testing** and your account is not a test user. Publish it to production. |
| The account disconnects after a week | The app was in **Testing**. Publish it to production and connect the account again. |
| **An admin lets nobody use a Google app of their own here** | The admin switched it off. Accounts already connected with your app stay but are not used until it is on again. |
| A feature says it needs an access | Its API is not enabled in your project, or its scope is missing under **Data access**. Add it and grant the access again in **Settings → Connectors**. |
