# Data

## Retention

1. Go to **Administration → Retention** and choose **Edit**.
2. Set **Keep messages (days)**. 0 keeps them for ever.
3. Set **Keep notifications (days)** and **Keep read notifications
   (days)**.
4. Choose **Save**.

While an anonymous poll is open, the server notes who leaves its
conversation, so that closing can name them among those who voted. The
note names no poll and no vote. It goes once no anonymous poll in that
conversation is open, when its poll is deleted, or when the person is
erased.

Older messages are deleted with their threads, files and reactions, and
so are documents nobody changed for that time and the earlier versions of
the others. A
channel owner can set a shorter time for a channel under **Retention** in
the channel. The page also shows how long the server keeps the audit log
and who asked an assistant; you cannot change those here. Drafts
nobody saved for 90 days are deleted; the server's `DRAFT_MAX_AGE`
changes that.

## Documents

1. Go to **Administration → Documents** and choose **Edit**.
2. Under **Who creates documents**, choose everyone who writes in a
   conversation, or its channel owners and admins. Whoever writes there
   edits the documents there are, either way.
3. Set how many documents a conversation may have and how large one may
   get. The page shows the highest value your operator allows.
4. Choose **Save**.

[Documents](../use/documents.md) says how people write them.

## Data sets

1. Go to **Administration → Data sets** and choose **Edit**.
2. Set how many data sets a channel may have, how many rows one keeps and
   how often it may be written. The page shows the highest value your
   operator allows. At its limit of rows the oldest go.
3. Under **Tools for each reader's own data**, choose the reading tools a
   data set may call with each reader's own connection. None is released
   until you choose it, and each reader is still asked first.
4. Choose **Save**.

[Data sets](../use/data-sets.md) says how people use them.

## Import from Mattermost

Brings the history of one Mattermost team into Aiyori.

1. In Mattermost, create a bulk export with its files and download the
   zip:
   `mmctl --local export create --include-archived-channels --include-profile-pictures`.
2. Go to **Administration → Import from Mattermost**, choose **Upload an
   export**, choose the zip and **Upload**. Wait until the import shows
   **Ready**.
3. Choose the **Team**. Tick **Bring in the bot** for each bot that
   should become an agent that runs outside.
4. Choose **Next: people** and check where each person goes.
5. Choose **Import**.

The upload limit is 2 GiB unless your operator set another. Your
operator puts a larger export, up to 8 GiB, on the server
([Import a Mattermost export on the host](../../../deploy/OPERATIONS.md#import-a-mattermost-export-on-the-host)).
It then shows on this page, and you go on from step 3 when it is
**Ready**.

### Where people go

| In Aiyori there is | The person goes to |
|---|---|
| a member account with their address | that account |
| no account with their address | a **New account**, which gets no mail; invite them when you are ready |
| an account with their name, or an admin's or disabled account with their address | only offered: they go there if you choose it |

To change it, choose **An existing account** and search by name or
address (for someone who used another address in Mattermost), or
**Skip**. No account is offered for two people. Guests and service
accounts are never offered. A person sent to an existing account takes
that account's name.

A person deactivated in Mattermost comes along as a disabled account,
with their messages and conversations. A skipped person, and one whose
address Aiyori cannot use, joins no channel. Their messages show under
"Removed account".

If a suggested account becomes an admin's or is disabled before the
import reaches the person, the import stops and shows the people again.
Check them and choose **Go on**.

An agent can map people through the API (`listImportPeople`,
`mapImportPeople`), for example from a CSV.

### What comes along

Channels, direct conversations, threads, reactions, pins, saved
messages, favorites, followed threads, files and square custom emoji.
User groups and webhooks do not. The
[reference](../../reference/mattermost-import.md) lists what happens to
each field of the export.

- An `@username` of someone the import brings becomes a mention of their
  account; `@channel`, `@all` and `@here` mention the whole channel.
  Nobody is notified. A mention of anyone else, such as a user group,
  stays text and is listed under **Skipped**.
- A new account whose person has not signed in yet gets their settings:
  language, clock, send key, density, theme, notification level,
  keywords, notifications per conversation, custom status and avatar
  (the avatar only with `--include-profile-pictures`). An existing
  account keeps its settings.

Lines the import could not take are listed under **Skipped** with the
reason. If the import stopped, choose **Go on**.

### Import again

Run the import again with the same export or a newer one of the same
team. It adds what is new or was missing, such as files, reactions,
favorites and mentions, and makes nothing twice. A message deleted since
stays deleted, an edited one keeps its text here, a reaction or
acknowledgement someone withdrew here stays withdrawn, and each setting
is brought over only once. Each person keeps the account they went to the
first time.

## Audit log

1. Go to **Administration → Audit log**.
2. Filter by person, action and dates.
3. Choose **Export as CSV** or **Export as JSON** to keep a copy.

Entries hold no message content.

## Erase a person

1. Go to **Administration → People** and open the person.
2. Choose **Delete** and their name, then **Delete account**.

Their sign-in, keys, drafts, scheduled messages, reminders, profile and
settings are removed. Their messages stay in their conversations under
**Removed account**. This cannot be undone.

A person can also download their own data and delete their account under
**Settings → Privacy**.
