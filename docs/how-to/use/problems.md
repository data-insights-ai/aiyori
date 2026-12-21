# Problems and questions

## I lost my phone or my passkey

Your passkey lives on your device or in your password manager. If a
passkey syncs through your password manager, your other devices still
have it: sign in there as usual.

If you cannot sign in anywhere:

1. Ask an admin of your workspace for a new invitation to your email
   address. The link comes by mail to the address of your account; the
   admin never sees it. An admin may do this only for a member who joined
   through an invitation that came by mail. In every other case ask the
   operator of your server, who runs `aiyori invite`:
   - you are an admin or have a compliance account;
   - your identity provider manages your account, or changed its
     address;
   - you joined through a link an admin handed you rather than one that
     came by mail, as a guest, or with single sign-on;
   - your account came from an import (Slack, Microsoft Teams);
   - the server sends no mail.
2. Open the link. Leave **Your name** empty, since you already have an
   account.
3. Choose **Create passkey and join**. The new passkey is added to your
   account; your messages and settings stay.

Then remove the lost device's passkey, so nobody can sign in with it:

1. On a device where you are signed in, go to **Settings → Devices**.
2. Under **Passkeys**, choose **Remove** beside the lost device's passkey
   and confirm. The sessions it started end at once.

If you cannot sign in anywhere, ask an admin to remove the passkey for
you (**Administration → People**). Your last passkey stays unless you
also sign in with single sign-on: without it you could not sign in
again.

## I get no push notifications on my iPhone or iPad

1. Open Aiyori from the Home Screen, not in Safari. If it is not there,
   add it: in Safari, tap **Share**, then **Add to Home Screen**.
2. In Aiyori, go to **Settings → Notifications** and turn on push for
   this device ([Notifications](notifications.md#get-push-notifications)).
3. Check that do not disturb is off and the conversation is not muted.
4. In the iPhone's settings, check that notifications for Aiyori are
   allowed.

## Aiyori says I am offline

Aiyori shows **You are offline** while your device has no connection. It
reconnects and catches up by itself when the connection returns. Your
messages are never stored on the device.

## My scheduled message was not sent

Open **Scheduled** in the sidebar. The message shows **Not sent** and
why. See [Drafts, scheduled messages and
reminders](later.md#when-a-message-was-not-sent).

## I cannot write in a channel

- **You are reading this channel as a visitor.**: you are not a member
  yet. Choose **Join** below the messages.
- **This channel is archived: it can be read, not written to.**: ask the
  channel's owner whether it can be unarchived.
- **Only posters can write in this channel.**: it is an announcement
  channel. React or reply in a thread if its owners allow it, or ask an
  owner to add you to its posters
  ([announcement channels](write.md#make-an-announcement-channel)).
- A private channel you are not in does not show at all. Ask a member to
  add you.
- An assistant answer says it cannot answer: the message names why, such
  as a missing AI provider. Ask an admin.

## I want to sign out on other devices

1. Go to **Settings → Devices**.
2. Choose **Sign out this device** beside each one, or **Sign out
   everywhere**.

## I cannot find something here

Ask an admin of your workspace. The admins' pages start at [Set up a
workspace](../administer/set-up.md).
