# Documents

A **document** is a text the people of a conversation write together, such
as an agenda, a plan or notes. A conversation can have many. Whoever reads
the conversation reads its documents; whoever may write there edits them.

In an end-to-end encrypted conversation only the members' devices read
them ([below](#in-an-encrypted-conversation)).

## Create a document

1. Choose **+** beside the message field, then **Document…**.
2. Enter a **Title** and choose **Create**. The document opens.

It is posted as a message, from which others open it. All documents of a
conversation are in its details under **Documents**, where you can add
one too. Your admin may leave creating them to channel owners.

## The channel document

Every channel has one document it shows first: what the channel is for,
its decisions, open questions and action items, links and files. Choose
the channel's name, then **Channel document**. The first person to open it
creates it. New members see it first when they open or join the channel,
if it is there by then.

Owners of the channel and admins can choose another document for this:
open it, then **…** and **Make this the channel document**.

## Show live data

**Insert live data** above the text puts something into the document that
stays up to date by itself:

- **Record entries**: the channel's decisions, questions or action items.
- **Poll**: a poll by the link to its message. You can vote in the document.
- **Answers from messages**: what a search of the messages finds.
- **Data set**: the rows of a channel's [data set](data-sets.md) as a
  table, a number with its trend, a line or a bar chart.
- **Recent in this channel**: a digest of the last days, which the agent of
  the channel's [upkeep](workflows.md#keep-a-channel-up-to-date) writes.

Everyone sees only what they may read themselves, so the same document can
show you less than others. A document holds up to 40 of these blocks, of
them 10 answers from messages; each answer is a search of its own for
everyone who scrolls to it.

## Write together

Several people can write at once. You see each other's text as it is
typed, and where the others are by a line with their name.

- The tools above the text add headings, lists, tasks, quotes, code,
  callouts, tables and links. As you type, `## ` starts a heading, `- ` a
  list, `- [ ] ` a task, and `**two stars**` make text bold. Markdown you
  paste is formatted the same way; Ctrl+Shift+V (⌘⇧V on a Mac) pastes it
  as plain text.
- **@** mentions a person or a group. Those who can read the document are
  notified once nobody has written for about two minutes, each once per
  document. **@channel** and **@here** notify nobody here.
- **Undo** takes back only your own changes, never someone else's.
- Ctrl-click (⌘-click on a Mac) opens a link.

There is no save button: the word at the top says **Saved** once
everything is stored.

## Comment on the text

Select the words and choose **Comment on the selection** above the text.
Your comment is a reply in the thread of the document's message, so it
notifies people as any reply does. The words stay marked while others edit
around them.

- **Comments** at the top opens the thread beside the text. The words a
  comment is about stand under it and lead to them.
- Click marked words to open their comment.
- When the words are deleted, the comment stays and says so.

## Let an assistant write

Ask an assistant in the conversation to create a document, or to change one:
“Add the decisions of this thread to the plan”. A workflow's agent step can
do it too.

- **The assistant has to be a member** of the conversation. Asked where it
  is no member, it can only answer, and says so.
- **The channel document**: “Create the channel document and write what this
  channel is for”. It creates the document when there is none. Only owners
  of the channel and admins make another document the channel document.
- **In another channel**: write to the assistant directly, “Create a
  document in #plans with these points”. You and the assistant must both be
  able to write there, and you confirm it before anything is created.

What the assistant writes is in the text at once or waits for a yes:

- Where the channel lets automation act, the change is in the text at once,
  with a line beside it and **Written by** below. **Undo** there puts the
  text back as it was. The mark goes once someone edits the text.
- Where automation only proposes, the change waits as a **suggestion** in
  the text. Everyone who may write there can **Accept** or **Reject** it, in
  the document or under **Waiting for you** in Activity. When someone
  changed the text it replaces since you saw it, you look at it again first.
- A change with a link or a mention that only came from outside, such as a
  website the assistant read, always waits, and says where it is from. Every
  suggestion lists where its links lead.

Undo is refused when someone changed the same text since. Go back to an
earlier version then, or edit it by hand. **Versions** also lists the changes
by automation you can still undo, such as text it removed.

## Go back to an earlier version

**Versions** at the top lists the text as it was, with who changed it. One
is kept once nobody has written for about two minutes, and now and then
during a long session.

Open a version to read it beside the text as it is now. **Restore this
version** brings it back for everyone. The text from before stays among
the versions, so you can undo this too.

## Write without a connection

Go on writing while the document is open. **Not saved yet** shows at the
top, and your changes join what others wrote once you are back. They also
last when you close the page on this device, until you sign out: open the
document there again to send them.

When your changes can no longer be saved, the page says why. After a long
time away (90 days, or less where your workspace keeps messages for less)
choose **Save as a new document**: your text becomes a document of its own
in the same conversation. The names it mentioned are plain text there and
notify nobody again; mention someone anew with **@**. The mention of a
deleted account or group stays as it was. Otherwise choose **Copy the
text** before you load the saved document.

## Rename or delete a document

Open **…** at the top of the document.

- **Rename** is there for everyone who may write in it.
- **Delete document** is for the person who created it, the channel's
  owners and admins, and for everyone in a direct message. It
  removes the text, the message and its thread for everyone and cannot be
  undone. When your organization has to keep the document for now, the
  dialog says so and nothing is deleted. The channel document cannot be
  deleted; choose another one first.

## In an encrypted conversation

The title, the text and the comments of a document are encrypted on your
device; the server stores them and cannot read them. You write as in any
other document, with these differences:

- Other people's cursors do not show, a mention notifies nobody, and of
  live data only a poll of the same conversation is available.
- There is no channel document.
- Changes that can no longer be saved can be copied, not saved as a new
  document.
- Assistants and workflows can neither read nor change a document, so there
  are no changes or suggestions by automation.
- The server's search does not find a document. The search on your device
  does, on each device among the documents it has read.
- **Versions** lists the texts that members' devices stored, as far as
  this device could read them. Someone added later reads the document from
  when they joined.
- A document you were just added to opens once a member who can read it
  has it open.

The devices check each other's changes. When yours finds one that does not
fit, it stops, says why and keeps the text it has:

- **Members' devices hold different texts**: nobody can write until one is
  chosen. Choose **Read** to compare them, then **Use this text** for the
  one everyone goes on with. **Keep this device's text as a new document**
  loses nothing.
- **The document was deleted and is listed again**: your device erased its
  text and opens the stored one only when you choose to.
- **Start from the stored text** lets go of the text on your device and of
  changes not sent. Compare with another member first if you can.
