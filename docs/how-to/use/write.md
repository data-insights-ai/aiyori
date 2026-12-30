# Write and organize

## Write a message

1. Open a channel or a direct message and type in the message field.
2. Press **Enter** to send. **Shift+Enter** starts a new line. In a list
   **Enter** starts the next item, and on an empty item it ends the list;
   in a code block it starts the next line. **Ctrl+Enter** (**Cmd+Enter** on
   a Mac) sends from anywhere.

The message field is one rounded bar, on a phone and at a desk alike:
**+** (**Add**), the text, the smiley (**Emoji and GIF**) and, at its
end, one round button. While there is nothing to send it is a microphone
(**Dictate**, see [Dictate a message](#dictate-a-message)) or, where
there is no dictation, a greyed **Send**; as soon as there is text, a
file or a GIF it is **Send**. The text grows as you write, to
six lines on a phone and twelve at a desk, then scrolls. On a phone
**Enter** starts a new line, and **Send** sends; at a desk **Enter**
does so too if you send with **Ctrl+Enter**. You can write on while a
message is on its way; the next one goes after it. If a message cannot
be sent, its text comes back into the field, and if you are elsewhere by
then, a notice takes you to it. What you wrote or attached waits for you
when you look at another conversation in between. Two new lines leave an
empty line, and the message shows its lines as the field does. A line
that starts with `- `, `1. `, `# `, `> ` or `---` turns into a list,
a heading, a quote or a rule as you type it.

**+** only adds to the message: **Attach files**, **Send later…**,
**Priority…** and **Revise with agent…**. What you choose shows as a
chip above the text, with **×** to remove it.

To format, select text: a bar appears over it with **Bold**, **Italic**,
**Strikethrough**, **Link**, **Code**, **Quote**, the lists and **Code
block**. On a phone it stands at the top edge of the field, clear of the
phone's own menu. With a keyboard, **Alt+F10** moves into the bar, the
arrow keys move along it and **Escape** goes back to the text.
**Ctrl+B**, **Ctrl+I**, **Ctrl+Shift+X** and **Ctrl+E** (on a Mac **⌘**)
format too. **Ctrl+Shift+U** adds a link; **Ctrl+K** does so for selected
text and otherwise opens **Jump to**.

The text shows its formatting as you write. You can also type it in
**Markdown**, and it turns into that format at once: `**bold**`,
`*italic*` or `_italic_`, `~~strikethrough~~`, `` `code` `` and
`[text](https://…)` for a link; at the start of a line `# ` to `### `
for a heading, `- ` or `1. ` for a list, `[ ] ` for a task, `> ` for
a quote, three backticks for a code block and `---` for a rule. Pasted
Markdown, tables too, keeps its structure, and an address pasted over
selected text links it. A table copied from a terminal, drawn with box
lines (as Claude Code prints one) or with `+---+` borders, becomes a
table; **Ctrl+Z** gives back the text as you pasted it. To send with
**Ctrl+Enter** instead, change **Send with** under **Settings →
Preferences**.

To mention someone, type `@` and their name. They get a notification. A
group handle such as `@backend` reaches all its members. `@here` reaches
everyone present, `@channel` everyone in the channel, if the workspace
allows it.

## Dictate a message

Press the microphone (**Dictate**) in an empty message field and speak;
press it again, press **Escape** or leave the field to stop. The words
go in where the cursor is. How they are written down, your admin
chooses:

- **In your browser.** The words appear as you speak, first as a guess,
  then corrected. Your browser's speech recognition does this, in the
  language Aiyori shows: Chrome sends the audio to Google, Edge to
  Microsoft and Safari to Apple. Firefox has no speech recognition, so it
  shows no microphone. Sending while it listens stops it and sends the
  corrected words only, without a guess still on screen.
- **By a service.** The field shows **Recording** and the time; after
  you stop, Aiyori sends the recording to the speech-to-text service your
  admin set up and puts its text in. The microphone's tooltip names the
  service. A recording can be up to two minutes long and then stops by
  itself. Sending while it records stops it and puts the text in instead;
  you then send the message. Guests have no microphone here, as the
  organization pays for the service.

The first time, the browser asks whether Aiyori may use the microphone.
An end-to-end encrypted channel never offers dictation: the words would
leave your device. Where there is no microphone, the button is a greyed
**Send** until there is something to send.

## Mark a message important or urgent

1. Under **+**, choose **Priority…**.
2. Choose **Important** or **Urgent**. Under **Acknowledgement**, choose
   **Request acknowledgement** if readers should confirm it.

The priority shows as a chip above the text and as a dot on **+**;
its **×** (**Remove the priority**) drops it. Replies in a thread take
no priority.

The message shows its label, and its notifications name it first. If it
asks for acknowledgement, the others in the channel see **Acknowledge**
and who acknowledged. Pressed again, it takes yours back.

## Attach files

1. Drop the files anywhere in a conversation you can write in, or in a
   thread to attach them to your reply there. Or paste them into the
   message field, or choose **Attach files** under **+**.
2. Wait until each file shows **ready**, then send. A file that is too
   large, blocked or whose upload failed holds the message back until you
   remove it.

An image in a message opens large when you select it. A PDF opens in
Aiyori's viewer, page by page and with zoom, also in an encrypted
channel. **Download**, in the viewer or beside the file, saves it.

The paperclip in the channel's header (on a phone **Files** in the
menu under the channel's name) lists the channel's files. There you search, filter, sort,
open and download them, or show the message each came with.

## Reply in a thread

1. Point at the message, or touch and hold it on a phone, and choose
   **Reply in thread**. On a phone you can also swipe the message to the
   right.
2. Write your reply. Tick **Also send to …** to show it in the channel
   too.

**Threads** in the sidebar lists the threads you started, replied in,
were mentioned in or follow; the filter button at the top shows only
those with new replies.

- To follow a thread, choose **Follow** at its top, or **Follow thread**
  in its first message's **More actions**.
- To stop, press **Following**, or choose **Unfollow thread** in a
  row's **Options** in the list or in **More actions**. A new reply of yours or a new mention
  follows it again.

To make the thread wider, drag the line between channel and thread, or
focus it and use the arrow keys. This device remembers the width.

## React, save and pin

Point at a message. Its bar shows the three emoji you used last, **Add a
reaction**, **Reply in thread** and **More actions**. On a phone, touch
and hold the message: a sheet opens with the emoji and every action.
With VoiceOver or a keyboard, choose the message's **Message actions**
button. **More actions** holds the rest:

- **Reply with quote** and **Forward…**
- **Mark unread from here** and **Remind** (see
  [Reminders](later.md#set-a-reminder))
- **Save for later**: adds it to **Saved**, which only you see.
- **Pin to the channel**: everyone sees it behind the pin in the
  channel's header (on a phone **Pinned messages** in the menu under
  the channel's name).
- **Copy text** and **Copy link**
- **Edit** and **Delete** for your own messages

## Edit or delete a message

1. Open the message's **More actions** and choose **Edit** or **Delete**.
2. For an edit, change the text and choose **Save**. The message shows
   **(edited)**. An edit you have not saved waits for you when you look at
   another conversation in between.

The workspace decides how long after posting you may edit or delete. A
deleted message shows as **This message was deleted.**

## Emoji and GIFs

- Type `:` and two letters of an emoji's name, such as `:tad`, and pick
  it from the list. Or write the whole name, such as `:tada:` or `:+1:`.
  The names are those Mattermost and Slack use. `:)`, `;)`, `:D` and
  `<3` show as emoji too.
- Write a custom emoji as `:name:`. **Settings → Custom emoji** lists
  them and, if the workspace allows, adds new ones.
- The smiley (**Emoji and GIF**) opens a picker with the tabs **Emoji**
  and **GIF**. It opens on the tab you used last. An emoji goes into the
  text. A GIF shows above the text until you choose **Send**, with or
  without text; its **×** takes it out again. A second GIF replaces the
  first. An email reply takes no GIF.
- Type `/gif` and a word to find a GIF for your message.
- Type `/` to see every command you can use. If a message starts with a
  `/word` that is no command, Aiyori asks before it sends it.

GIFs work only if an admin turned GIF search on.

## Start a poll

1. In the composer, choose **+**, then **Poll…**.
2. Write the question and the options. **Add option** adds one; the
   arrows beside an option move it up or down, and **×** removes it.
3. Choose whether each person picks **One option** or **Several
   options**, whether votes are **Changeable** until the poll closes or
   **Final** once cast, and whether the ballot is **Open** or
   **Anonymous**.
4. If you like, choose **Close at a set time** and **Remind who has not
   voted**, each with a day and a time. The reminder comes once, before
   the poll closes.
5. Choose **Post poll**. Aiyori posts it, in the thread if you write in
   one.

A poll needs 2 options or more, at most as many as the workspace allows
(20 unless an admin set fewer), each once. A field with a problem says
so under it. **Poll…** is there when the workspace lets you create
polls; an admin may leave that to admins. In an end-to-end encrypted
channel the poll is sealed (below).

Faster: type `/poll`, the question and the options, each after a `|`,
such as `/poll Where do we have lunch? | Pizza | Sushi`, and send it.
That poll takes one option per person, changeable votes and an open
ballot.

**Voting.** Choose your option and **Vote**. On a changeable poll,
choose another option and **Change vote** until it closes; a final vote
stays. A poll whose ballot is open shows each option's result, such as
"3 of 7 votes, 43 %", beside its bar, and who chose it, and updates as
votes come in.

**Anonymous polls.** Nobody sees who chose what: not the sender, the
admins, the API or an export. While the poll is open nobody sees a count
or how many voted; you see only that you voted. When it closes, everyone
sees how many voted and, if three people or more did, the result of each
option; with fewer, the counts stay hidden. Until it closes, the poll
says that someone with the database and the server's key could link
voters and their choices; closing deletes that link. Only people vote,
no agent.

**Closing.** The poll's sender and the channel's owners choose **Close
poll**; a poll with a set time closes by itself then. Nobody votes
afterwards. If **Record the outcome as a decision** stayed on, the
option with the most votes goes into the channel's record as a decision.
A tie adds nothing, nor does an anonymous poll with fewer than three
voters.

An assistant asked in a conversation can post a poll there too.

### Polls in encrypted channels

In an end-to-end encrypted channel, **Poll…** seals the question and
the options on your device, as it does a message. The server learns
only that the message is a poll, whether votes are changeable or final,
and when it closes. Your vote is sealed on your device too; the server
learns who voted and when, never what. Each member's device opens the
votes and counts them, so everyone sees the same result and who chose
what.

- Such a poll has no reminder and records no decision: both would need
  the server to read the poll.
- Your device counts a vote only from the person it is listed under,
  from a device of theirs it trusts now, for this poll, and with an
  option the poll has. A vote that fails this is not counted, and the
  poll says how many were left out. A vote of someone who left the
  channel stops counting.
- A device that joined after votes were cast cannot open them, nor
  one that shows the poll only more than 7 days after the channel's
  group changed, nor one that missed votes cast before the group was
  started anew: it keeps the keys for votes no longer, so a stolen
  device opens fewer old votes. The poll says how many it cannot open
  and counts them nowhere; it never guesses. Votes your devices opened
  are in your key backup, so a device you restore from it knows them,
  your own among them.
- At the closing time your browser stops taking your vote by its own
  clock. Before that, the poll's sender and the channel's owners can
  **Close poll**.
- The server could withhold a vote from the list, or list one the voter
  replaced, as it can withhold any message: devices count what it
  lists.

**Anonymous polls in encrypted channels.** With the ballot
**Anonymous** nobody sees who chose what, not even the server. This
protection has not been checked by outside experts. Such a poll always
has a closing time, 15 minutes to 30 days ahead, and nobody closes it
earlier.

- Your vote goes to the server by itself at a random time within the
  hour, so that the time does not tell it is yours. Keep Aiyori open, or
  open it again before the poll closes; otherwise your vote may not
  count, and the poll says so. If you changed your vote and the change
  comes too late, your earlier vote counts.
- The result shows once the poll closed, and only with three votes or
  more. If everyone chose the same, it tells each choice. Members can read
  who voted, not what, through the API then.
- Only the device you voted on can change your vote. A device that joined
  the channel after the poll was posted, or was restored from your key
  backup, can neither vote nor count.
- A member and the server together could show members different polls to
  find out who voted for what. While the poll is open it shows a poll
  code: if your anonymity matters, compare it with the others before you
  vote. The same code means the same poll. If your device finds out after
  the poll closed, it says so and shows no result. Too few votes for a
  result can have the same reason, so the poll shows the poll code then
  too. A poll whose sender is not verified takes no vote.
- Under the result stands a check code. Members who see the same code
  were shown the same poll and counted the same votes: compare it if the
  outcome matters.
- The poll warns you if it lists more votes than members proven to have
  taken part, as after an account was deleted, and shows no result where
  those votes could change the outcome. It says so if your own vote is
  missing or was replaced. Tell the others in the channel then: only your
  device can notice it.
- The server sees the network address from which a vote comes. If that
  must not point to you, vote from a network others use too. An operator
  who changes the server to spy on a poll can find out which sealed vote
  is yours, and with the help of a member what it says. So can a member
  who gets hold of a backup made while the poll was open.

## Start a video call

Type `/meet` and a title if you like, such as `/meet Weekly`, and
send it. Aiyori creates a Google Meet call in your name and posts a card
with its title and link, in the thread if you write in one. Everyone who
reads the conversation can join. If your admin turned transcripts on,
the transcript of the call's first meeting arrives in the channel; for
the next meeting, start a new call.

The first time, Aiyori asks you to connect a Google account: choose
**Connect Google Meet** and sign in at Google. Back in Aiyori, choose
**Start the call**. Calls are created in your first Google account under
**Settings → Connectors**. Aiyori may only create calls in your account
and see those it created.

To disconnect, go to **Settings → Connectors** and choose
**Disconnect** beside the account. Aiyori's access is revoked at Google;
the calls already posted stay. Your accounts also go when your Aiyori
account is disabled or deleted.

The command is there once an admin has set up Google Meet.

## Link a group to a channel

1. Open the channel, choose **Details**, then **Members**.
2. Under **Linked groups**, pick the **Group** and choose **Link group**.

The group's members join the channel now; of a large group, the first 25
at once and the rest within the next minutes. Unlinking takes them all out
at once. Who joins the group later joins the channel. Who leaves the
group leaves the channel, unless they were added by hand or are in
another linked group. Removing someone by hand, or leaving, keeps them
out until they join a linked group again, a group is linked anew, or
someone adds them.

The members list shows **through @group** beside those who came through
a group. Each join and leave shows in the person's notifications.

Channel owners and admins link and unlink groups:

- Admins link any group.
- Owners of a public channel link any group.
- Owners of a private channel link only a group they created that no
  identity provider manages.

A guest never joins through a group. A channel cannot be made private
while it has a link its owner could not make in a private channel;
remove that link first. More in
[User groups](../../explanation/user-groups.md).

## Make an announcement channel

In an announcement channel only a few post, and everyone else reads:
company news, releases, HR notices.

1. Open the channel, choose **Details**, then **About**.
2. Under **Posting**, choose **Edit**, set **Who can post** to **Owners,
   admins and posters (announcement channel)** and choose **Save**.
3. Under **Posters**, choose **Add posters** and pick people, groups
   or agents.

The channel's owners and the workspace's admins always post. Everyone
else is a reader: instead of the message field they see **Only posters
can write in this channel.** Under **Posting** you choose what readers
may still do:

- **Readers can react**: on by default.
- **Readers can reply in threads**: on by default. A reply stays in its
  thread; a reader never sends it to the channel too.

Readers always acknowledge a message that asks for it, and answer the
buttons and forms a poster sends them.

Who counts as a poster:

- A group's members post while they are in the group, also a group
  synced from Google Workspace or your identity provider.
- A guest posts only when named as a poster, never through a group.
- An agent answers, runs tasks and workflow steps in the channel only
  when named as a poster.
- An API key, a workflow, a shared channel's other side and a
  meeting's transcript post as their account (a person's own workflow
  as that person), so only when that account is a poster.

The rule holds for everything that adds to the channel: messages,
replies sent to the channel too, edits, quotes and forwards into it,
pins, files, drafts, scheduled messages (checked again when they are
sent) and calls' cards, also in an
end-to-end encrypted channel. Messages brought in by an import
keep their authors, whoever posts now. Changing the mode, the readers'
rights or the posters is recorded in the audit log.

## Turn off link previews in a channel

Aiyori shows the title and description of the pages a message links to.
A channel's owners and the workspace's admins can stop this for the
channel:

1. Open the channel, choose **Details**, then **About**.
2. Under **Link previews**, choose **Edit**, clear **Previews of new
   links** and choose **Save**.

From then on, links posted in the channel get no preview, and no
outside site is asked about them. Previews already shown stay. Turning
it on again fetches nothing for links posted while it was off, and a
message posted or edited while it was off gets none later, not even for
a link an edit adds. When the
workspace has turned previews off, a channel cannot turn them on. An
end-to-end encrypted channel never gets previews. When the channel is
shared with another organization, their server honours the switch for
messages from here if it runs Aiyori 0.2.0 or later; an older or
modified server may still fetch previews of them.
