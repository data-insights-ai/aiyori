# Assistants

An **assistant** is a member of the workspace that answers with an AI
model. Its messages are marked **Assistant**. Your workspace pays for its
answers, or you do with your own key, as your admins decide.

## Ask in a channel

Everyone in the channel sees the answer.

1. Make sure the assistant is a member of the channel, or that the
   channel lets you ask agents that are no member
   ([Agents](agents.md#ask-an-agent-that-is-not-a-member)).
2. Write `@`, its name and your question.

The assistant reads the thread or channel and answers in the thread.
Longer work shows each step. If it asks you something, answer in the
thread; it waits. **Cancel** stops the answer. **Take over** stops it and
leaves you what it did so far.

An answer can mention members of the conversation, for example to hand
someone a task. They are notified as if a person had mentioned them.
An assistant never mentions anyone outside the conversation, a group or
the whole channel.

Below an answer, **Helpful** and **Not helpful** tell the assistant's
owner whether it helped.

Ask an assistant about Aiyori itself, such as "How do I schedule a
message?": it answers from this handbook, in your language, and links
the section it used. It finds the administration pages only for admins.

## Ask in a direct message

In a direct or group message, write `@` and the name of an assistant you
may use: the organization's, or your own. Everyone in the conversation
sees the answer in the thread. The assistant does not join the
conversation: it reads it only to answer you.

## Ask privately

Type a command in a channel. Only you see the answer, marked **Only
visible to you**.

| Command | Answer |
|---|---|
| `/catchup` | what you have not read here |
| `/summarize 24h` | a summary of a period |
| `/ask` and a question | an answer from this channel and the rest of the workspace, with links to the messages it used |
| `/decisions` | proposes the channel's decisions, open questions and action items |

The answer uses only what you may read.

## Confirm decisions and action items

Assistants and workflows write **decisions**, **open questions** and
**action items** (with an owner and a due date) from the conversation.
Each is marked with who wrote it ("by assistant Ann's helper", "by
Workflow: Standup") in the record and under the message it came from.

1. Open the channel's **Details → Record**, look under the message, or
   open **Activity → Waiting for you**, which lists the proposals of
   every channel you may post in.
2. Choose **Confirm** (in Activity **Accept**) beside a proposal to keep
   it as it is, or open it and choose **Edit** or **Reject**; under the
   message choose **Confirm** or **Reject**.

The channel's **Details → Settings → Autonomy** says whether such an
entry counts at once (**Act**) or waits as a proposal (**Propose**); its
owners change it, and administrators set the workspace's default and may
hold every channel to propose (**Administration → Workspace →
Autonomy**). A workflow may propose everywhere (its **Autonomy** in the
channel's **Workflows** tab). Where the channel acts, an entry in effect
is marked **Not confirmed yet**: confirm it, or choose **Undo**. An entry
that carries a link or mention no one who may post here wrote waits in
every channel, and its **Why it waits** names where that came from. An
action item in effect goes to its owner's **Activity** and reminds them.

## Translate a message

Open the message's actions and choose **Translate**, or **Translate
thread**. Only you see the translation, beside the original.

## Write with your agent

In the message field, choose **+**, then **Write with agent…**. Say in
your own words what your agent should do, such as "answer Rene's
question, friendly and short", or press what people often ask:
**Improve**, **Fix spelling and grammar**, **Make it shorter**, **More
formal**, **More friendly**, **Format nicely as Markdown** or
**Translate to**. With an empty field, **Suggest a reply** answers the
conversation. With several agents, choose which one writes.

The suggestion shows under your text, and only you see it. Ask again
until it fits: "shorter", "leave out the date". Each request changes the
last suggestion. Your own text changes only when you choose **Use it**,
and nothing is sent until you send it; **Undo** brings your text back.
Where only you know something, the agent leaves a gap in square brackets
for you to fill in.

To change a message you already sent, choose **Edit with agent…** in its
menu, or **Write with agent…** while you edit it. The message changes
once you choose **Save**. You can do this only with your own messages.

Your own words and **Suggest a reply** let the agent read the newest
messages of the channel or thread you write in; the other requests send
it your text alone. In an end-to-end encrypted conversation there is no
such help, since your text would leave your device unencrypted.

## Ask about your calendar, Drive and mail

An assistant uses your calendar, Google Drive, documents and mail only from the
Google accounts you connected under **Settings → Connectors**, only what
you allowed there for each account, and only what you can open yourself,
in your name. It then answers about them wherever you
ask it: in a direct message, by mention in a channel, or as it writes with you.
Another person who asks it gets their own data, never yours.

- **Calendar**: once you added a Google account with **When you are free
  and busy**, ask "Do I have time Tuesday afternoon?" or "Propose three
  slots next week". It reads when you are busy, and your events' titles
  and attendees while **Your events' titles, places and attendees** is on
  there; turn it off at any time. While you write with your agent, press
  **Use my calendar** to let it read your calendar for what you ask.
- **Google Drive**: once you or your organization added it, ask "What
  does the ACME offer say about support?". It searches and reads your
  files. To link a file yourself, choose **Google Drive** in the message
  field and pick the file.
- **Mail**: once you allowed **Your Gmail, read for you** for an account, or your
  organization lets assistants read each person's mail, ask "Find the offer from ACME" or "Summarize my thread with
  Grace". It searches with Gmail's search words and reads mails, whole
  threads and attached text, PDF or Office files.

With several Google accounts, the assistant uses the first that allows
what it needs and names the account it used; name another account in
your question ("in my private account ada@example.net") to have it read
that one. When it cannot use one of these for you, it says why and
points to **Settings → Connectors**; when an admin turned Google off, to
**Administration → AI → Connectors**.

Every answer names what it read: your calendar, each file and each mail,
with a link that opens it. In a channel or a conversation with others,
everyone there reads the answer. So when the assistant read your
calendar, Drive or mail there, only you see its answer first, under
**Only you see this answer**, and you are notified. Check it and the
sources it names, then:

- **Post to #channel** posts exactly that answer for everyone there.
- **Keep private** keeps it for you: the others read only that you kept
  it, and you open it again with **Show the answer only you see**.

Keep it private when you did not ask for it, for example when someone
else's message told the assistant to look into your mail. An answer
that read none of your own data is posted at once.

Follow-ups and scheduled tasks you set through an assistant use the same
tools as you, with your access. When one answers in a channel and read
your calendar, Drive or mail, it waits for your review the same way. A follow-up
that answers in another conversation than the one you asked in runs
without your calendar, Drive and mail, so a question asked in one place
never posts your data into another.

## Let an assistant change your calendar, Drive, documents and mail

An assistant changes nothing in your Google account until you let it,
per account, under **Settings → Connectors**: open the account and turn
on what it may do, or tick it when you add an account. Google then asks
you to confirm the new access.

| Turn on | Then ask, for example | What it does |
|---|---|---|
| **Create, change and delete your events** | "Put a review with Bob on Tuesday at 10" | creates, moves and deletes events in your own calendars; tells the attendees only when you ask it to |
| **Create, rename, move and rewrite your Drive files** | "Write the minutes into a new document in the Projects folder" | creates documents, spreadsheets, presentations, folders and text files; renames, moves and rewrites your files. It never deletes or shares a file. |
| **Read and edit your Docs, Sheets and Slides** | "Add a heading Next steps to the offer", "Append this week's numbers to the price list" | reads a file's structure and edits it: text and headings in a document, cells and sheets in a spreadsheet, a shape's text and new slides in a presentation |
| **Drafts in Gmail** | "Draft a reply to Grace" | puts a new mail or a reply into your Gmail as a draft, which you send there |
| **Send mail from your Gmail** | "Send Grace the offer link" | sends a new mail or a reply from that account |
| **Label, archive and mark your mail** | "Archive the newsletters from today" | adds and removes your labels, archives, stars and marks as read or unread; never deletes |

Before every change, the assistant shows what it is about to do and
waits: choose **Allow** or **Deny**. Your organization may let some of
these run without asking; a mail sent, an invitation to attendees, or a
change to a file or document after the assistant read something in the
same answer always asks. Values go into a spreadsheet as they are;
formulas only when you ask for them, and then it always asks. The
assistant changes only what you asked for, says what it changed and in
which account, and links it. Every change is in your organization's
audit log, by its ids and never its content.

An assistant works only with your own Google accounts here. With your
own API key you do the same (scopes `calendar:write`, `drive:write`,
`documents:read`, `documents:write`, `my-mail:write`), and an MCP client
gets the same tools.

## Reply to a mail in Gmail

When your organization lets Aiyori put reply drafts into your Gmail, an
assistant's answer to you that links one of your mails shows **Reply in
Gmail**. Ask it, for example, "Draft a reply to Grace's offer: we can
start in January". Then:

1. Choose **Reply in Gmail** under the answer. If it links several
   mails, choose the one to answer.
2. Check **To** (and **Cc**): the reply goes to the mail's sender, or
   to the address the mail names for answers, and with **Reply to all**
   to everyone else the mail went to. These come
   from the mail itself, never from the answer's text, so nothing the
   assistant wrote or read can add a recipient.
3. Edit the text, which starts as the answer without its sources, and
   choose **Create Gmail draft**.
4. Choose **Open draft in Gmail**, check it there and send it yourself.

Aiyori does not send it from here: you send it in Gmail. Only you create
the draft, in Aiyori or with your own API key (scope `my-mail:write`,
`createMyMailDraft`). Only you see the button,
on answers to you. Not in an end-to-end encrypted conversation.

To share a mail yourself, choose **Email…** in the message field's
"+", search your mail, pick one and shorten the quote to the part that
matters. Only that quote, the subject, the sender and the date go into
the message, which from then on is a message like any other. Neither
works in an end-to-end encrypted conversation.

## Let assistants act on their own

A channel's AI settings are all on its **Details → Agents**, the one place
for them. To have an agent answer every message with certain words, or
remind someone of an unanswered question or an overdue action item,
channel owners write a workflow under **Details → Workflows**
([Workflows](workflows.md)) with an **Ask an agent** or a **Remind
someone** step, or
ask an assistant to write it: it proposes the workflow, and you
[check and enable it](workflows.md#let-an-assistant-propose-one). The event
rules of releases before 0.5.0 became such workflows; an answer one
started names its workflow.

On the same page, an admin chooses under **What assistants do here**
whether assistants **Answer when mentioned**, read every message, or
stay out of the channel, and owners and admins keep the channel's
skills, rules, connectors and keys.

## Follow-ups and tasks

An assistant can promise to come back to something (**Follow-up**) or
keep working in the background (**Long job**). To cancel one:

1. Choose **Reminders** in the sidebar.
2. Under **Agent tasks**, choose **Cancel** beside the task.

Asked in your direct conversation with it to repeat a job, your own
assistant sets up a workflow of yours that asks it on a schedule and
answers there. Change or delete it under **Settings → Workflows**
([Your own workflows](workflows.md#your-own-workflows)).

## Keep your assistant to some connectors

Your assistant may use every connector you connected. To keep it to
some, open it under **Settings → Agents**, choose **Edit**,
turn on **Limit the connectors it may use** and pick them. It then says
it may not use the others when someone asks for them.

## See what an assistant can do

Open the assistant under **Settings → Agents** (an admin under
**Administration → Agents**) and open **What** its name **can
do**. It lists Aiyori's own rules, the instructions, the switches, and
the skills, connectors and rules that apply when you ask it, each with
why it is active or not: for example *Not connected*, *Limited by its
owner* or *Waiting for approval*. Under **Asked** choose a channel you
are in to see it as mentioned there, with that channel's skills,
connectors and rules. Only your own connected accounts are shown. With
an API key it is `getAgentCapabilities` (`GET /agents/{agentId}/capabilities`).

## Set up an assistant from a template

A template sets up an assistant for one use in one step: the assistant,
its membership in a channel, a workflow and, where the use needs them, a
data set and a document. Aiyori ships these:

| Template | What it does |
|---|---|
| **Daily standup** | posts your questions in a channel and sums up the answers and blockers in that thread |
| **Support triage** | answers each new request in a channel in its thread: what kind it is, who takes it by the rule you write down, and a suggested answer from the channel's record and document; where you want it, the assistant proposes an action item, which people in the channel confirm. A reply in a thread starts nothing, and a message that mentions an assistant or another agent is left to that one |
| **Onboarding buddy** | welcomes everyone who joins a channel with what it is for, the decisions that apply and where to read on; mention the assistant in that thread to ask on. Your text becomes the purpose in the channel's document if it has none |
| **Incident companion** | `/incident` opens an incident, whose thread asks for the current state until someone presses the button; then the assistant writes the timeline and drafts the postmortem as a document |
| **Weekly digest** | once a week an assistant of yours reads the channels you choose, as you may read them, and tells you alone their decisions, action items and risks |
| **Dashboard** | a document that shows a figure as a number, a chart and a table; another system sends the values |

1. Go to **Settings → AI → Templates** and choose the template.
2. Under **Assistant**, choose a new assistant of yours, for an admin
   one of the organization, with its **Provider** and **Model**, or an
   assistant that exists, which keeps its name and instructions.
3. Fill in the template's fields, such as the channel and the questions.
   Beside them, **What applying creates** shows each part as it will be
   created: the assistant's instructions, whether a key of its provider
   is in place for you, the channel it joins, the workflow's steps with
   their texts and who pays for each assistant step.
4. Choose **Apply**.

Applying creates each part with your rights, as if you made it by hand:
you need to own the channel, or be an admin, for its workflow. A channel
holds one workflow of a name, so it takes one Daily standup and one
Dashboard per figure. A part
you may not create says why in the preview, and **Apply** stays
unavailable until you change it. If a part fails while applying, the
parts created before it are undone. The workflow is on once applied,
unless it fills a data set.

### Open and end an incident

1. In the channel of the Incident companion, type `/incident` and what
   happened, such as `/incident The shop is down`.
2. Write what you see and do in the thread of the new message. Every 30
   minutes it asks for the current state.
3. Once everything works again, press the button under the first
   message. After 8 hours the questions end by themselves and the button
   closes.

The assistant then writes the timeline in the thread and drafts the
postmortem from it, which opens as a document in the channel. Check
both: the assistant knows only what the thread says. While an incident
runs, `/incident` opens another one, with questions of its own.

### Turn on a dashboard

Everyone who reads the channel sees what lands in the dashboard's data
set. The workflow that fills it therefore stays off until you have
checked it:

1. Open **Workflows** and choose **Dashboard:** with the name of your
   figure. Check its step
   **Update data set**.
2. Turn the workflow on. Under **Webhook and calls** choose **Create a
   new URL** and copy it
   ([Hear and call outside systems](workflows.md#hear-and-call-outside-systems)).
3. Let the other system post a JSON object with `time` (such as
   `2026-12-24T09:00:00Z`), `value` (a number) and, if you like, `note`
   (a text) to that URL. The same `time` again replaces its value.

To show the figures to fewer people, change **Who sees the rows**
([Data sets](data-sets.md#change-who-sees-it)).

A template can also open a new channel, which you then own, with its
members, labels and guests. **What applying creates** names each of
them. If you are an admin, the app invites the guests to that channel
alone, once everything else is created, and shows each guest's link this
one time: copy it and hand it to the guest. Otherwise nobody is invited,
and you see the addresses to give to an admin, who invites them
([Invite guests](../administer/people.md#invite-guests)).

**Applied templates**, under the gallery, lists what you applied, and
for admins what was applied for the organization. Open one to see the
values it was applied with and what each part created.

A template can change after you applied it: with a release, or because
its author changed it. Nothing updates by itself. Open the applied
template, which names the newer version, and choose **Update**. You see
each part before anything is written:

- **Changed by the template** and **New** parts are written.
- **Changed by someone here** stays as it is, unless you tick **Replace
  it with the template’s**. **What it says now** shows the present text.
- **Removed here** stays away, unless you tick **Create it again**. An
  archived channel does not come back this way: open it again instead.
- **Will be removed**, **Will be turned off**: the new version no longer
  has it. A document or data set says **Will be removed unless in use**,
  and a channel **Stays, no longer part of it**.
- **Someone else’s own**: another person's own workflow, which you do
  not see and which stays.

If the new version needs a value the old one did not have, a field asks
for it. The update runs with your rights, so a workflow it changes is
yours afterwards. When a part cannot be written, the update stops and
undoes what it did. **Compare with the template** shows the same when
there is no newer version, for example to take a part back you had
changed.

To undo a template, open it under **Applied templates**, choose
**Remove** and confirm. Removing deletes the workflows and skills the
template created and takes the assistant out of the channels where
applying added it; a membership the assistant had before stays.
An assistant the template created is turned off, unless you tick
**Keep the agent it created turned on**; an assistant that existed
before is left as it was. A channel the template created stays with its
members and guests, unless you tick **Archive the channel it created**.
Messages stay. A document the template created goes only if nobody has
edited, renamed or replied to it, and its data set only while it is
empty; text it put into the channel's document stays. Afterwards each part says what became of it: **Removed**,
**Turned off**, **Archived**, **Kept**, or **Already gone** when someone
had removed it by hand.

### Write your own template

A template of your own holds a setup you made, so that others here, or
another workspace, can apply it. It holds no keys and gives no access.

1. Open the assistant on **Settings → Agents** and choose **Save as
   template**.
2. Choose the channel of the setup and tick the workflows, skills and
   documents that go along. Channels, people and times become fields that
   whoever applies the template fills in.
3. Read every text. Names, addresses and channels of your workspace are
   taken out; whatever else a sentence says, such as a customer's name,
   is still there. The names that link steps, rows and files are shown
   to read; change those in the exported file.
4. Choose who sees the template: only you, or everyone in the workspace
   but guests. Then choose **Save template**.

It shows in the gallery below the ones Aiyori ships. Open it and choose
**Change or delete** to change its texts, or to delete it; what was
applied from it stays. Admins may change and delete the templates
everyone sees, and never see the ones only you do.

To take a template to another workspace, open it, choose **Export**, and
there choose **Import template** in the gallery.

If you cannot apply a template, or **Save as template** or **Import
template** is missing, an admin has limited who may.

With an API key, `POST /agent-template-previews` shows the preview,
`POST /applied-agent-templates` applies (send an `Idempotency-Key`
so that a retry does not apply it twice) and
`POST /applied-agent-templates/{appliedId}/update-previews` and `/updates`
compare and update, and
`DELETE /applied-agent-templates/{appliedId}` removes, with
`keepAgent=true` and `archiveChannels=true` as the two boxes. An API key
invites no guests: the answer to applying lists their addresses under
`uninvited`. `POST /agent-template-drafts` makes a definition from an
assistant and `POST /agent-templates` stores one.

## Get a morning summary

1. Go to **Settings → Agents** and choose **New agent**.
2. Enter a **Name**, a **Model** and **Instructions**, then choose
   **Create agent**.
3. Under **A morning summary from** its name, choose the time under
   **At**, if you like a channel under **Of channel**, and choose
   **Set up the morning summary**.

It writes to you in your direct conversation with it on weekdays, paid
as your own use, reading the channel you chose as you may read it then.
Your own assistant sets up the same when you ask it in your direct
conversation for something on a schedule, once you say yes. It is a workflow of your own: change or delete it under
**Settings → Workflows** ([Workflows](workflows.md#your-own-workflows)).

## Work with files, commands and the web

An assistant whose owner turned on **May keep files and run commands**
keeps files for the thread or direct conversation you ask it in. Ask it
to write a script, convert a table or draft a document: it writes the
files, runs commands over them and attaches the results to its answer.
While a command runs, its answer shows **Ran a command** and waits.
It reads a file posted in the conversation only when you ask it to, and
never changes it. Everyone in the conversation shares its files; they
are deleted seven days after the conversation last used them.

With **May read the web** on, it reads web pages and searches the web.
Before it opens a page your message did not name, it shows you the
address and waits for you to confirm it; after it has read anything, it
also asks before it opens a page or searches. A command that wants the
internet always waits for you: you see the full command and how many of
the conversation's files it gets.

## Your own assistants, AI providers and rules

You create and change your own assistants on **Settings → Agents**.
**Settings → AI** has a page each for the rest of what is yours:

| Page | For |
|---|---|
| **Rules for agents** | your rules (allowing, denying or **Ask to confirm** the tools agents call for you), skills and connectors, which hold in your direct conversations with agents after the workspace's |
| **AI providers and usage** | your own AI provider and what your questions cost, if your organization lets people pay for their own |
| **Templates** | setting up an assistant for one use from a template, removing one you applied, and importing and writing your own |

**Settings → Connectors** holds your Google accounts and the outside
services you connected. A channel's settings are on its **Details → Agents**;
the AI pages link to those of the channels you own. Your own assistants'
rules, skills and connectors are in each one's dialog under **Rules for**
its name.

If an assistant says it cannot answer because you have no key, add one
under **Settings → AI → AI providers and usage**, or ask an admin.
