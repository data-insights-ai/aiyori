# Profile, settings and privacy

Open **Settings** from the sidebar. Your choices apply on all your
devices.

## Edit your profile

1. Go to **Settings → Profile**.
2. Fill in **Name**, **Title**, **Pronouns**, **Phone** and **Time zone**.
   Tick **Show my email address** if everyone in the workspace may see it.
3. Under **Picture**, choose **Choose image** to add a photo.

When you sign in with Google or link your Google account, its picture
becomes your picture, unless you uploaded one, and a later sign-in takes
it again when it changed there. **Picture** says whether the one shown
is **Uploaded by you** or **From your Google account**. Removing your
upload shows the Google picture at once. Removing the Google picture
leaves your initials until you upload one or sign in with Google again.

Aiyori shows every time in your profile's time zone. A new profile takes
your device's zone. When your device is in another zone, for example on
a trip, a notice offers to switch:

- **Use …** sets the device's zone in your profile.
- **Keep …** leaves the profile as it is. The notice does not come back
  for that pair of zones.

Others see on your profile what time it is for you. To keep your time
zone off your profile, clear **Show my local time**. Your own times still
follow it, and so do the assistants and agents that work for you: they
are told your time zone.

## Set a status

1. Open the menu under your name in the sidebar and choose **Set a
   status**.
2. Pick an **Emoji**, write a text and choose when to **Clear after**.
3. Choose **Save status**. **Clear status** removes it.

The same menu holds the theme, **Sign out** and **Sign out and forget
this device**. Both end push notifications in this browser. Use the second on a device you do not keep: it also
deletes the encrypted messages and keys stored there and removes it from
your devices. If your key backup is not up to date, Aiyori asks first:
messages kept only on this device would be lost, and the device stays
listed until you remove it from another device. **Only sign out** keeps
it; **Cancel** leaves you signed in.

## Choose how Aiyori looks

Go to **Settings → Preferences** and choose **Theme**, **Density**,
**Language**, **Time format** and **Send with**. **Density** sets how much
room the controls and rows take: **Compact**, **Comfortable** (the
default) or **Spacious**.

Under **Sidebar and conversations**:

- **Group unread conversations** puts unread channels and conversations
  in an **Unreads** section at the top of the sidebar. A muted one goes
  there only when you are mentioned.
- **Show join and leave messages** shows a line in a channel when
  someone joins, leaves, is added or is removed.
- **Show link previews** shows previews of linked pages under messages,
  where your workspace fetches them.
- **Previews of my new links**: whether links you post get a preview (the
  title and description of the page), where the workspace and the channel
  allow them. Off, your new links get none, and a message you post or
  edit meanwhile gets none later either; previews already shown stay.
  In a channel shared with another organization, their server honours it
  when it runs Aiyori 0.2.0 or later; an older or modified server may
  still fetch a preview of your links.

## Manage your devices

1. Go to **Settings → Devices**.
2. Under **Sessions**, choose **Sign out this device** beside a device,
   or **Sign out everywhere**.
3. Under **Passkeys**, choose **Remove …** beside a passkey and confirm
   with **Remove passkey**. The passkey no longer signs in, and the
   sessions it started end at once.

A sign-in ends by itself after 30 days, or after 7 days without use. If
you lost a device, see [I lost my phone or my
passkey](problems.md#i-lost-my-phone-or-my-passkey).

## API keys

**Settings → API keys** creates keys that let scripts and AI agents act
for you. See [Build an agent](../build-an-agent.md).

## End-to-end encrypted channels

When an admin turned encrypted channels on, a private channel can be made
**end-to-end encrypted** when it is created: tick **End-to-end
encrypted** under **Who can see it**. It stays
encrypted. Its messages and files are encrypted in your browser and
readable only on the devices of its members, not by the server, its
admins or assistants. A lock in the channel's header marks it.

What an encrypted channel does not have: search (the server cannot read
its messages), reactions, editing, quoting, forwarding, translation,
drafts kept on the server, scheduled messages, priorities, GIFs, slash
commands, workflows, data sets, assistants and integrations. Its composer
adds files, [polls](write.md#polls-in-encrypted-channels) and
[documents](documents.md#in-an-encrypted-conversation).
Outside the channel (saved messages, pins, threads, reminders, search)
its messages say that they open in the channel.

### Set up your keys

Open **Settings**, then **Encryption**, name the passkey (your browser's
name is filled in, so you can tell your passkeys apart) and choose **Set
up with a passkey**. You get a recovery code. Write it down and keep it safe: it is
shown only once. Your keys go into a backup that only your passkeys and
this code open. Nobody else can recover them, not even an admin. If you
lose every passkey and the code, your encrypted messages are gone.

On another device, open **Settings**, then **Encryption**, and open the
backup with a passkey or the recovery code. The device then reads the
messages your other devices opened before.

**Renew the recovery code** and removing a passkey each ask for one of
your passkeys and give you a new code; the old code stops working.

### Reset your keys

If you lost every passkey and the code, or someone else saw your code,
choose **Reset the keys** under **Settings → Encryption**. Renewing the
code is not enough when someone saw it: older copies of Aiyori's
database keep the backup that the old code opens, with your identity key
in it. A reset gives you a new identity key and a new, empty backup. Your
devices leave the encrypted channels until a member adds them again, the
other members see that your key changed, and the encrypted messages you
could read so far can't be opened again.

If you reset because a device was lost or someone else used it, make
sure the old devices are gone: in each encrypted channel's
**Encryption** tab, the list of changes shows a member removing your
devices. If it doesn't, compare your fingerprint there with a member's
view of you, in person or on a call. If they still see your old
fingerprint, the server is holding your new key back and your old
devices can still read the channel: create a new encrypted channel and
add the members again.

### Who can read a channel

A member comes into an encrypted channel when a member adds them: the
channel's **Encryption** tab lists members who are waiting, with **Add**.
Until then the composer says that the device can't write yet. The tab
also lists who changed the group; a change against the rules is marked
**Not allowed**.

Messages sent before you joined say so; your key backup may have them if
you were in the channel on another device.

A change to the group that breaks the rules is marked **Not allowed** in
the **Encryption** tab. A change that no member's browser can apply is
skipped once most members' browsers report it, and the channel goes on:
the tab says "A change by … could not be applied and was skipped". A
member whose changes are skipped again and again can't change the group
for an hour. When only your device can't apply a change, it joins the
group again by itself; someone added by that change is then listed as
waiting, and you add them yourself.

If your device still can't follow the channel's encrypted group, the
composer says so and offers **Start a new group**. Any member can do
this, once a member's device reported a change it couldn't apply. The
channel gets a new encrypted group, the devices of the people in it are
added, and the tab says who started it. Messages from before stay
readable on the devices that could read them, also on a device that was
behind, if it catches up within 30 days.

If the composer says the channel's encryption couldn't be loaded, your
device is offline or the server didn't answer. Check your connection and
choose **Try again**; there's nothing to reset.

### Compare keys

The first time your browser sees a person's identity key, it trusts it.
That protects you from a server that changes the key later, not from one
that showed a wrong key the first time. To be sure, compare the person's
fingerprint in the **Encryption** tab with them, in person or on a call,
and choose **Mark as compared**.

When a person's key changes, the channel shows a warning with the new
fingerprint. A new key can mean they set up again, or that someone is
listening in. Compare it with them before you choose **I compared it,
accept**. Until then their devices are not trusted. A message marked
**Unverified sender** came from a device your browser does not trust, or
is not where its sender put it.

## Download your data

1. Go to **Settings → Privacy**.
2. Choose **Download your data**. You get one file with your account,
   settings, messages and files.

The same page shows **How long things are kept**.

## Delete your account

1. Go to **Settings → Privacy**.
2. Choose **Delete my account** and confirm.
3. If you signed in more than 10 minutes ago, Aiyori asks you to
   confirm it's you: use your passkey, and the deletion goes on. With
   single sign-on you sign in at your provider and come back to the
   page; then choose **Delete my account** once more.

Aiyori removes your sign-in, keys, drafts, scheduled messages,
reminders, profile and settings. Your messages stay in their
conversations under **Removed account**. This cannot be undone.

If you are the last admin, the workspace needs another admin first.
