# Notifications

The settings on this page are under **Settings → Notifications**.

At a desk, the bell at the top opens **Activity** in a panel: the same
items as the Activity page, and its number is how many there are,
reactions to your messages left out. Open
an item, mark it done with the tick, or choose **Mark all done**, which
marks what the list shows: a reaction that arrived after the list was
shown stays. Direct
messages and thread replies are not notifications: their conversations
and threads are in Activity until you read them.

## Decide what waits for you

At the top of the Activity page, **Waiting for you** lists, oldest first
and with how many, everything an agent or a workflow left for your yes:

- a **message** one of your agents proposes: **Send**, **Edit** or
  **Discard** it;
- a **skill** an assistant proposes to add or change: **Review** opens
  it to compare every file, then accept, edit and accept, or reject it;
- a **tool call** an assistant's answer waits for, or a question it asks
  you: confirm or refuse it, or answer it, as under the answer;
- an **entry** an assistant proposes for a conversation's record:
  **Accept** or **Reject** it;
- a **change to a document** that automation suggests in a conversation
  you post in: **Accept** or **Reject** it, as in
  [the document](documents.md#let-an-assistant-write);
- the **first write of a workflow** into a data set you may write to:
  **Show all rows** lists what it writes; **Accept** or **Reject** it;
- a **question of a workflow** that asks you: **Answer on the message**
  leads to its message, where its buttons answer it;
- a **workflow whose calls wait** for you to confirm them (a version
  saved with an API key): **Open the workflow to confirm** leads to it,
  where **Confirm calls** lets its runs call out. You confirm only there,
  signed in in the browser, never with an API key;
- a **workflow an assistant proposed** to you: **Open the workflow to
  check it** leads to it, where you
  [enable or delete it](workflows.md#let-an-assistant-propose-one).

The list follows changes live. Only what comes up in a large
conversation (from 100 people) appears once you open Activity again. The
places these come from (the conversation, the record, **Settings → AI →
Skills**) say how many wait and lead here. Through the API they are one collection, `/proposals`.

## Get push notifications

A push notification reaches your phone or computer even when Aiyori is
closed. It names who sent the message and the conversation, never the
message text.

1. Under **Push notifications**, turn on **Push to my browsers while I am
   not using Aiyori**.
2. Choose **Receive push in this browser** and allow notifications.
3. Repeat step 2 on each device: the browser on your laptop, your phone.

On a device that could receive push but does not yet, Aiyori shows
**Get notifications on this device** at the top. **Turn on** does steps 1
and 2 at once; **Not now** hides it on that device for 14 days, **Do not
show again** for good.

**Browsers that receive push** lists your devices. **Remove** stops push
to one. Signing out stops push in that browser, and **Sign out
everywhere** in all of them: after the next sign-in, choose **Receive
push in this browser** again.

| When | Push |
|---|---|
| You typed or clicked in a focused Aiyori window within the last 2 minutes | after the delay, if still unread |
| An Aiyori window has the focus, but nobody typed or clicked in it for 2 minutes | yes |
| The Aiyori window is behind other windows or apps, or only open in a background tab | yes |
| Do not disturb is on, or the conversation is muted | no |

While you use Aiyori in a focused window, a notification waits. If you
have not read it after the delay under **Push to my other devices**, it
goes to all your browsers, your phone among them. Choose **At once, even
while I use Aiyori**, **After 2 minutes unread** (the default) or **After
5 minutes unread**.

Each device alerts you once: a browser that receives push shows no
second notification for the same message.

Reading a conversation in a browser closes that browser's notifications
of it; a notification of a thread reply closes when you read that
thread.

Your other devices follow:

- The next push to a device also closes what you have read elsewhere
  since.
- Chrome and Firefox close them shortly after, without waiting for one,
  up to twice a day and only if you opened Aiyori there in the last
  three days. Browsers allow a site only a few pushes that show nothing.
- Safari, on the iPhone, iPad and Mac, allows none, so there it is always
  the next push.

To check a device, choose **Send test notification**. Each browser shows
one at once, and the page says for each whether it was sent, refused by
its push service for now, or is no longer reachable and was removed.

If the section says **This server sends no push notifications**, your
workspace has not set up push. Ask an admin.

### On iPhone and iPad

Push works only when Aiyori is on the Home Screen.

1. Open Aiyori in Safari, tap **Share**, then **Add to Home Screen**.
2. Open Aiyori from the Home Screen and follow the steps above.

Until you do, Aiyori shows these steps at the top of the page. **Not
now** hides them for 14 days, **Do not show again** for good.

## See the number on the app's icon

The [installed app](get-started.md#install-the-app) shows on its icon how
many things ask for you: conversations with new direct messages, mentions,
threads with new replies, reminders and the like. Reactions and channels
that only have new messages do not count, so the number can be lower than
the bell's, which counts such channels. Signing out takes it away; on a
device you were signed out of from elsewhere, once the app is opened there.

- **Allow notifications** for the app, or Safari shows no number. On a Mac
  you can switch it under **System Settings → Notifications → Aiyori**.
- **While Aiyori is closed**, a push brings the current number. When you
  read something on another device, it can stay too high until the next
  push or until you open the app.
- **Android** shows a dot at most, and Firefox no number.

## Choose what alerts you

1. Under **Notify me about**, choose:
   - **All new messages**: every message in your conversations.
   - **Mentions and direct messages**: mentions, direct messages, replies
     in your threads, keywords and reminders.
   - **Nothing**: only reminders. Everything still shows in Activity.
2. Under **Push notifications to my phone or closed browser**, choose
   what reaches you by push: **Same as above**, or another level, such as
   every message by push while the screen alerts only for mentions.
3. Turn **Play a sound with desktop notifications** off to see them
   silently.
4. Under **Keywords**, enter words that should alert you, separated by
   commas.

For one conversation, choose its name at the top to open its menu. Set
its own level under **Notify me about** and **Push notifications**,
choose **Ignore mentions of everyone (@channel, @here, @all)** so those
count as plain messages there, or choose **Mute**; a muted conversation
shows **Muted** beside its name.

## Reactions to your messages

When someone reacts to a message of yours, Activity shows one entry for
that message, such as "Anna, Ben and 2 others reacted 👍 🎉 to your
message", with the conversation. A new reaction updates the entry,
makes it unread again and moves it to the top; a reaction taken back
leaves it, and the entry goes when no reaction is left or you leave the
conversation. Opening the entry shows your message highlighted and
marks the entry done; reading the conversation alone does not.
Reactions count toward no badge: neither the bell's number nor
the unread counts of your conversations. Your own reactions never
count, nor do reactions in a muted conversation. No email lists them.

Under **Reactions**, choose:

- **Off**: reactions tell you nothing. Choosing it removes the entries
  there are; so does muting a conversation for its entries.
- **Activity only** (the default): the entry in Activity.
- **Activity and push**: the entry, and a push that gathers the
  reactions of a few minutes and names who reacted last, never the
  message text.

Reactions from assistants, for example in observe mode, count only
with **Reactions from assistants** on.

## Alerts while Aiyori is open

With the focus in the Aiyori window, a new notification shows inside the
page, and nothing when its conversation is open and scrolled to the
newest message. Without the focus, even when the window is visible
behind others, it shows as a browser notification:

1. Under **Browser notifications**, choose **Allow browser
   notifications**.
2. Confirm in your browser.

If the browser blocks them, allow notifications for Aiyori in the
browser's site settings.

In the browser, the sound comes from an open Aiyori tab: it plays once per
notification when the window has no focus, after you first clicked or
typed in Aiyori, and only with **Play a sound with desktop notifications**
on. When push reaches this browser, the push notification brings the
sound instead, except in Chrome on macOS, which shows push without sound:
there the open tab plays it. With no Aiyori tab open, a push notification
in Chrome on macOS shows without sound.

## Pause alerts

- For a while: at the top, choose **Pause notifications** (the moon) and how long, such as
  **For 1 hour**. While the pause lasts, the moon is highlighted. **Resume notifications** in its menu ends the pause.
- Every week: under **Notification hours**, choose the **Days**, **From**
  and **Until**. Outside these hours, do not disturb is on.

Others see that you do not want to be disturbed. Notifications are kept
and shown when the pause ends.

## Get a daily email

1. Under **Email digest**, turn on **Send me a daily digest of what is
   unread**.
2. Under **Send at**, choose the hour.
3. Open the link in the email Aiyori sends you to confirm your address.
   No digest comes before that.

The digest holds no message text and skips days with nothing unread. If
it says **This server sends no mail**, ask an admin. If it says that the
mail server refused your address, check the address in your profile:
Aiyori tries a refused one at most once a day.

## Get an email about unread mentions

1. Under **Email digest**, choose under **Email me about unread mentions
   and direct messages** how long one may stay unread: **After 15
   minutes** or **After an hour**.
2. Confirm your address as for the digest, if you have not yet.

The email lists what stayed unread that long, without message text, at
most once per interval and never during do not disturb. It comes only
while you are away: what arrived before you last used Aiyori in a focused
window is left out, and so is a mention that is not pushed to you either
(a muted conversation, do not disturb). It works with or without the
daily digest.
