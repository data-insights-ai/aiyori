# Workflows

A **workflow** does something in a channel on its own: it posts, asks
people, runs a poll, writes to the channel's record or sets a reminder.
It has one trigger (**When**) and a list of steps (**Then**). Why
workflows work the way they do: [ADR 0037](../../adr/0037-workflows.md).

Open the channel's **Details → Workflows**, or **Settings → Workflows**
for your own ([below](#your-own-workflows)). Everyone in the channel sees
its workflows, their steps and the state of their runs. The channel's
owners and the workspace's admins create and change them. Direct
conversations and end-to-end encrypted channels have no workflows.

## Create a workflow

A workflow is built on a page of its own, the **workflow builder**. It
opens from **New workflow** or a workflow's **Edit** in the channel's
**Workflows**, and from the admins' overview of workflows.

1. In the channel's **Workflows**, choose **New workflow**.
2. Give it a **Name**. It is unique in the channel.
3. The list shows **When** (the trigger) and **Then** (the steps). Choose
   a row to open its form in the panel beside the list (on a phone, over
   it). Under **When**, choose what **Starts** it and fill in its fields.
4. Choose **Add step** where the step goes: before a step, or at the end
   of a list. Pick the **Kind of the next step**, then fill in its form.
   **Move up**, **Move down**, **Move to branch** and **Remove step**
   change the order; a row marked **Has problems** has a field to fix.
   On a wider screen the workflow is also drawn as a graph beside the
   list: choose a step there to open its form, drag a kind from **Add a
   step** onto a place, or drag a step to move it. The arrow keys go
   from step to step, and a step's menu moves it without dragging.
5. Choose **Save version**.

Your changes are a draft until you save a version: the workflow runs on
its saved version, and a run finishes on the version it started with.
The draft stays while you leave the page and come back.

Aiyori checks the workflow as you save. Each problem is marked on its
field, for example a channel you cannot read or more steps than the
channel allows. If your admins let only admins create workflows, the
builder says so when you save.

A workflow acts for the person who saved its steps or turned it on last:
**Acts for** names them. It does only what that person may do, in the
places they reach. If someone else saves changed steps, it acts for them
from then on, and the builder warns them before they save. Renaming it,
turning it off and changing its autonomy keep whom it acts for.

What a workflow posts comes from its own account, named
**Workflow: \<name\>**, not from you. The account joins a channel the
first time the workflow posts there, and leaves when the workflow is
deleted.

## Export and import a workflow

Open the workflow and choose **Export**. Everyone who reads the workflow
can. The file is JSON and holds its name, its trigger and its steps, for
example to keep a copy or to show somebody how it works. It
holds neither the workflow's signing secret nor its runs. The texts and
the URLs in its steps are in it, and a URL may carry a key, so read it
before you pass it on.

To import a file:

1. Choose **New workflow** where the workflow should be.
2. Choose **Import a file** and pick it. It replaces the draft; nothing
   is created yet.
3. Fix the fields marked **Has problems**. Channels, people and agents are
   named by their id, so in another workspace choose them again.
4. Check each URL and connector its steps call: saving in the browser
   confirms these calls.
5. Choose **Save version**. The workflow acts for you.

Scripts and agents do the same with the API: `getWorkflow` gives the
`name` and the `definition`, and `createWorkflow` takes them together with
the `scope` and its `channelId` or `labelId`.

## Let an assistant propose one

Ask an assistant for something that should happen on its own: "every
Monday at 9, ask #team what is planned". It writes the workflow and
answers with a link. What it wrote is a proposal that only you see. It
runs nothing and calls nothing until you enable it.

Open it from the link, from **Waiting for you**, or in the list of
workflows, where it stands as **Proposed**. The builder shows, above the
steps:

- who proposed it, and when it is deleted if you do not enable it (after
  30 days);
- **Links, mentions and targets you did not write**: addresses, people,
  channels, connectors and what a connector is told, which the assistant
  took from a web page, a file or somebody else's message or chose
  itself, with where it read them. Check each one: whoever wrote that
  text may want your workflow to send something there;
- what starts it, and what each step does and reaches. A value in double
  braces is filled in when it runs: check the step it comes from.

Change what you like and choose **Save version**. Then choose **Enable
workflow**: it is now yours and runs with your rights, as if you had
written it. This also confirms the calls its steps make to other systems. Or choose **Delete proposal**.

An assistant proposes only what you may create yourself: a workflow of a
channel you own, or one of your own. Up to 20 proposals wait for you at a
time.

## Triggers

| Trigger | In the builder | Starts a run |
|---|---|---|
| `schedule` | **On a schedule** | at **Times** of day in a **Time zone**, on **Weekdays** (every day when empty) or on a **Day of the month**; or **Every … minutes** instead of times |
| `message` | **When a message is posted** | when a person posts in the **Channel** (this one unless you choose another). Each filter you set must hold: one of the **Words**, the **Pattern** (RE2), the **Sender**, **Only messages with a file**, **Only messages outside a thread** (a reply then starts nothing), **Only messages that mention no agent** (a message that does is left to that agent) |
| `member` | **When someone joins** | once for each person who joins the **Channel** |
| `command` | **When started with a command** | when a person types its **Command** in this channel or starts it (below) |
| `webhook` | **When an outside system posts to it** | when an outside system posts a JSON object to the workflow's webhook URL (below) |
| `recordChanged` | **When the record or a document changes** | when, for an entry of the **Channel**'s record (a decision, an open question, an action item), **An entry is written** (proposed or in effect), **changed** (its text, owner or due date, or reopened), **confirmed** by a person, or **done or answered**; or, with **An entry is overdue**, when a question or action item that names a person is still open **Overdue after … minutes** past its due date or after the question took effect. **Kind of entry** limits it to one kind. **A document is updated** is about the channel's [documents](documents.md) instead |
| `quiet` | **When it gets quiet** | when nobody wrote in the **Channel** for **Quiet for … minutes** (10 when empty) **after at least … messages** of people (5 when empty), and at the latest **after … minutes** from the first of them (120 when empty), also while people go on writing |
| `form` | **On a form's answer** | when a person answers the form that the workflow keeps in the **Channel** (below), or presses a button of a message it posted |
| `poll` | **When a poll closes** | when any poll in the **Channel** closes, by its deadline or by a person |

A schedule fires at most as often as the channel's shortest interval
allows. After downtime it fires its missed times once, not once per
time. A time that passed while the workflow was off fires nothing.

Messages of a workflow, an assistant or an integration start no
`message` trigger, and only people start a `member` trigger.

A `recordChanged` trigger starts one run per entry and change: once
when it is written, confirmed or overdue (per due date), once each time
it is done or changed. An entry that was already overdue when the
workflow was turned on starts nothing. It reads the entry as the
workflow's owner (a workspace workflow as its own account), so it hears
only channels they read. The run keeps the entry's id, not its text: a
step that names `{{trigger.text}}` reads the text when it acts, so an
edited entry shows its new text and a removed one none. An **Ask an
agent** step gets the entry's id, not its text, and reads the channel's
record itself. An entry a workflow wrote, or an assistant answering for
one, starts the next workflow one level deeper, and past the policy's
depth nothing starts. To remind people of overdue action items, as an
event rule of kind `actionItem` did, use **An entry is overdue** with a **Remind
someone** step for `{{trigger.owner}}` with the text `{{trigger.text}}`.

**A document is updated** starts one run per version of the document that is
kept: once nobody wrote in it for two minutes, after 200 changes or 2 MiB of
them while people go on writing, and before someone restores an earlier
version. A restore can so start two runs: one for the text it replaces and
one, two minutes later, for the text it brings back. A version that reads as
the one before starts nothing.
`{{trigger.document}}` is the document's id, `{{trigger.message}}` its
message and `{{trigger.text}}` its title when the step acts, also in an
**Ask an agent** step. The values of an entry, such as
`{{trigger.owner}}`, stay empty. A version workflows wrote in starts the
next workflow one level deeper, as an entry does, and never the workflow
that alone changed it.

### A form that stays

With **On a form's answer**, the workflow posts a form in the channel
once it is on: its **Text**, up to ten **Questions** (each a name and the
label people see) and one to five **Buttons** that send it. Each person
answers once, and each answer starts a run. Saving a changed form posts a
new one and closes the old; turning the workflow off closes it. When the
channel's retention removes the form, the workflow posts it again; when
someone deletes it, the workflow pauses, and enabling it posts the form
again. Under its
text the form says that whoever manages the workflow can read the answers.

The steps read `{{trigger.person}}`, the label of the pressed button as
`{{trigger.action}}` and an answer as `{{trigger.values.<name>}}`. An
answer is text and never chooses a channel, a person or a URL.

## Steps

| Step | Does | Gives later steps |
|---|---|---|
| **Post a message** (`post`) | posts the **Text** (Markdown) in a channel, or with **Message** set to the webhook's message, the message the webhook's body describes as an [incoming webhook](../administer/integrations.md#webhooks-and-slash-commands) would post it; the answers to its buttons and form go to its **Action URL** | the message |
| **Ask people and wait** (`ask`) | posts the **Question** with **Buttons** (1 to 5) that only the chosen **People** (up to 50) can press, and waits. **Go on** at the first answer or when everyone answered. Someone who left the place is not waited for. **Remind after … minutes** reminds who has not answered, once. **Stop waiting after … minutes** ends the wait (7 days when empty) | who answered, the chosen button, whether it timed out |
| **Start a poll** (`poll`) | posts the **Question** with a poll of 2 to 20 **Options** and waits until the poll closes. **People may choose several options** and **Votes** (changeable or final) work as in a poll you start yourself. It closes after **Stop waiting after … minutes** (7 days when empty) | the message, the options and their counts as text, the number of voters, the winning option or a tie; if someone deleted the poll, that it was deleted |
| **Ask an agent** (`agent`) | asks the **Agent** in a channel with the step's **Instruction** and waits for its answer: up to an hour for one that runs in Aiyori, up to a day for one that [runs outside](#ask-an-agent-that-runs-outside); in your own workflow it may also read a channel you read, **Reads**, as you may read it when it runs | the answer's message and text |
| **Add to the record** (`record`) | posts the **Text** and writes it to the channel's record as a decision, question or action item (**For** names its owner). With **Wait for a decision** it waits until a person accepts or rejects a proposal | the entry, its message, whether it is in effect, the decision, whether it timed out |
| **Write in a document** (`document`) | writes the **Text** (Markdown) in **A new document** with a **Title**, **At the end of a document**, or **Under a heading**, where it replaces what stood there ([below](#write-in-a-document)) | the document, its message and title, whether it is in effect |
| **Update data set** (`dataset`) | writes a row of **Values** into a **Data set** of a channel, or one row for each entry of a JSON list named under **List of rows** ([Fill a data set](data-sets.md#fill-it)); not in a workspace workflow | how many rows |
| **Write to who started it** (`tell`) | sends the **Text** (Markdown) as a direct message from the workflow's account (from you, in your own workflow) to the person who typed the command or answered the form; the channel sees nothing. It needs one of these two triggers, goes after the answering post in a command that works in every channel, and fails when another workflow, an agent or a service account started the run, or when the person can no longer read the channel | |
| **Remind someone** (`remind`) | sets a reminder with a **Text** for a **Person** who reads the channel, at once or **In … minutes** | |
| **Wait** (`wait`) | waits a number of **Minutes**, or **Until** a time of day in a time zone | |
| **If … otherwise** (`condition`) | compares values (**equals**, **contains**, **is greater than**, **is empty**) and runs the steps under **If it holds** or under **Otherwise**. **Holds when** all comparisons or any of them hold | |
| **Call an outside system** (`call`) | sends a signed request to the **URL** with a **Body** of **Fields** or the trigger's message or command, and waits until it was delivered (retried as webhooks are) | the answer's status and its JSON fields |
| **Run branches side by side** (`parallel`) | runs 2 or more **Branches** of steps side by side, up to the policy's branches per parallel step (5 by default; **Add branch**, **Remove branch** in the step's form). **Go on** when all branches ended, when any one did, or when a number of them did (**Branches to wait for**). Then the branches still open are canceled: their buttons and polls close, an agent's answer stops | which branches ended, by number from 1, and how many; each branch's steps give their own values to the steps after the parallel step |
| **Repeat steps** (`repeat`) | runs the **Steps of a round** again **Every … minutes** until someone presses a button of an earlier message, an entry of the record is done, **For … minutes** are over or **At most … rounds** ran (200 when empty). A new round closes the buttons the last one posted, and the button it waited for closes when it ends without a press. Each interval is at least the shortest one the channel allows | how many rounds ran, what ended it, who pressed the button |
| **Start another workflow** (`start`) | starts a **Workflow** that starts with a command, with a **Text** as its input. With **Wait until it ended** it goes on when that run ended, at the latest after **Stop waiting after … minutes** (7 days when empty) | how the other run ended, whether the wait timed out |
| **Use a connector** (`connector`) | calls a **Tool** of a **Connector** with **Inputs** ([below](#use-a-connector)) | the tool's answer and its JSON fields |

**Post a message**, **Ask people and wait**, **Start a poll**, **Ask an agent**, **Add to the record** and **Write in a document** act in this
channel unless you choose **Another channel** you may post in. The
**Thread** of **Post a message**, **Start a poll** and **Ask an agent** is the channel, the
thread of the trigger's message, or one thread for the whole run (the
default). For a command typed in a thread, both are that thread.

Only the **Instruction** instructs an assistant. Values from the trigger
or earlier steps reach it as material, not as instructions.

Where only admins create polls, only an admin can add a **Start a poll** step.
Polls themselves: [Start a poll](write.md#start-a-poll).

A step in a branch reads the values of the steps before the parallel
step and of its own branch, not those of another branch. Steps nest up
to four levels deep. Every step has **If it fails**:
**Stop the run** (the default), **Go on with the next step**, or **Run
the steps for failures** listed under **Steps when it fails**.

A workflow never starts itself again, directly or through others: saving
one that would is refused, and runs that start each other end at the
policy's depth. Canceling a run leaves a run it started.

### Ask an agent that runs outside

**Agent** also lists agents that run outside Aiyori: your own (for an
admin all of them) and those that are members of the channel. Such a step works by
messages:

- It posts the **Instruction** in the channel, mentioning the agent. The
  values it names follow in a block marked as material, so that the agent
  can tell your words from what others wrote; whether it does is up to
  who runs it. Everyone in the channel reads the message, and it
  goes to the agent's operator outside Aiyori.
- The agent answers in that message's thread; the workflow goes on with its
  first message there. When that thread already holds a question to the
  same agent without an answer, the step asks in the channel instead. An agent that is no member of the channel is asked only where
  a mention of it by the person the workflow acts for would be
  ([Agents](agents.md)).
- Under the chosen agent the editor says when it is not in the channel and
  cannot answer there, or gets only the question and not the thread. Add it
  to the channel, or as the channel's owner let it read the thread.
- **Stop waiting after … minutes** says how long the step waits: 1440 (24
  hours) when empty, from 5 minutes to 10080 (7 days). Without an answer
  by then the step fails with **The agent did not answer in time.**, and **If it fails**
  says what the run does next. A later answer stays in the
  channel and does not change the run.
- When the agent's webhook does not take the question, the step fails with
  **Its agent could not be reached.**
- When the instruction with its values is longer than a message (40000
  characters), nothing is posted and the step fails. Name fewer or shorter values.
- **Retry** on such a run asks the agent again, in a new message.

Nobody is billed in Aiyori for the answer.

## Hear and call outside systems

A workflow with the trigger **When an outside system posts to it** has
its own webhook URL. Open the workflow, then under **Webhook and calls**
choose **Create a new URL** and copy it: it is shown once, and a new one
replaces it. The system posts a JSON object (at most 256 KiB) to it; each
field is a value of the run as text, `{{trigger.body.<field>}}`, and the
whole body is `{{trigger.body}}`. A value from the body never chooses a
channel, a person, an agent or a URL. In a channel's workflow, with
**Allow a name and icon of its own** on the trigger, a **Post a message**
step that posts the webhook's message shows it under the `username` and
`icon_emoji` the body names, still marked as the workflow's. Your own
workflow posts as you, so always under your name.

A **Call an outside system** step sends to the **URL** written in the
step, never one a value names: https, or http to a host admins listed as
internal, which only a workspace workflow or a channel's one an admin
owns may call; your own workflows never do.
Its **Fields** are texts that may hold values, such as
`{{trigger.body.ticket}}`; its answer gives `{{steps.<id>.status}}` and
each JSON field as `{{steps.<id>.answer.<field>}}`. Each request is
signed as outgoing webhooks are (`X-Aiyori-Signature`) with the
workflow's signing secret: **Show a new signing secret** shows a new
one once. A receiver that wants a bearer token gets one per URL, sent
only to that URL.

A call sends data out of Aiyori, so saving or turning on a workflow in
the browser confirms its calls. A version saved with an API key waits at
its first call until its owner chooses **Confirm calls** in the browser;
they get a notification once per version, and it waits for them in
**Waiting for you** on the Activity page. A newer
version replaces the request, and runs of the version before that still
waited are canceled. Your own workflow waits for
you alone. For a workspace workflow, the
admin who last saved or turned on the version confirms, and their
confirmation counts only while they are an admin. If the owner of a
workflow that calls an internal host is no longer an admin, its calls
there fail, also those already being retried.

## Write in a document

A **Write in a document** step changes the channel document of its
channel, opening one if there is none, or a **Document** the trigger or an
earlier step gave. **Under a heading** finds the first heading with the
text of **Heading** and replaces everything below it up to the next
heading of the same or a higher level; a document without that heading
gets heading and text at its end. A part of more than 50 blocks is too
long to replace, and the step fails.

The change is marked with the workflow's name and people undo it in the
document. Where the workflow or the channel only proposes, or when the
text holds a link or mention that no person of the channel wrote, it
waits in the document as a suggestion until someone accepts it.

A channel's workflow writes as its own account, with its owner's rights.
Where only channel owners and admins create documents, only they can add
a step that creates one, also the channel document it would open first.

## Use a connector

A **Use a connector** step calls one tool of a
[connector](../administer/ai.md). A channel's workflow uses the connectors of
its channel and those the organization lets it use; a workflow of your own
uses yours, your Google account among them. You write the tool's name as
the connector gives it; no value of the run chooses the connector or the
tool.

Each of its **Inputs** is a text that may hold values, such as
`{{trigger.text}}`. The answer is `{{steps.<id>.answer}}`, and each field of a
JSON answer `{{steps.<id>.answer.<field>}}`.

A tool that only reads runs at once. A tool that writes, or does not say
that it only reads, needs a yes:

- **For each call**, the step posts a message in its channel that shows the
  tool, the inputs, the account it uses and whom a mail reaches; a hidden
  character shows as its code, such as `⟨U+202E⟩`. Only the workflow's
  owner, for a workspace workflow the admin who last saved or turned it on
  and still is one, can choose **Allow** or **Refuse**. When someone else
  takes the workflow over, the message closes and they are asked. On
  **Refuse**, and when nobody answers in time (7 days when empty), the step
  fails. So does one whose inputs are too long for a message.

  When the run fills a data set that not everyone in the channel sees, the
  message leaves out the inputs and whom they reach. Choose **open the run** in
  it to read them, then **Open the question to allow or refuse it**. If the
  person asked may not see the data either, the step fails.
- **Once for the workflow**, where the workspace's settings
  for [**Always allow**](../../explanation/trust-rules.md) have **Rules for
  recipients hold in scheduled tasks and workflows** on: then saving it in the browser, or **Confirm calls** for a version an
  API key saved, is the yes.

The step asks for each call in any case when the call deletes for good,
pays or shares outside, when a value of the run fills in where it goes,
and, for a connector other than the built-in ones, when a value of the run
fills any input of a tool that writes.

## Keep a channel up to date

**Channel upkeep** is a workflow that comes with Aiyori. Once the channel
was quiet after new messages, an agent reads them and

- adds decisions, questions and action items to the channel's record, and
  closes those that are done,
- changes the [channel document](documents.md#the-channel-document) where
  something in it is no longer true,
- writes a short digest of the last days, which a document shows with
  **Insert live data → Recent in this channel**.

It posts no message of its own. If the channel has no document yet, the
first run creates it, as long as the person it acts for may post there. In a channel where automation only proposes
([Autonomy](#autonomy)), it creates none, entries and changes of the
document wait for a person, and it closes nothing. The record says which agent closed an
entry; you can reopen it. Nobody checks the digest before it shows, and
the block says so.

An owner of the channel or an admin turns it on:

1. Add the agent to the channel.
2. In the channel's **Workflows**, choose **Turn on** under **Channel
   upkeep**.
3. Choose the **Agent**, and when it runs: after how many **Minutes
   without a message**, after how many **New messages at least**, and how
   many **Minutes at the latest** after the first of them.
4. Choose **Turn on**.

It then stands in the list of workflows with its runs and their cost, and
**Turn off** and **Delete workflow** work as for any other; **Change
upkeep** below the list opens its settings. It acts for the person who
turned it on or changed it last. The channel side pays for its runs, and
they count toward the channel's runs per hour, but it takes no place among
the workflows a channel may have.

## Use values between steps

A text field can hold values of the trigger and of earlier steps. Type
`{{` in the field, or open **Values of the trigger and earlier steps**,
and pick one. It is written as `{{trigger.text}}` or
`{{steps.<id>.winner}}`, where `<id>` is the earlier step's **Step id**.
There is no logic in a text: a value is put in as it is.

A field that names a channel, a person or an assistant takes a choice
from the list, or a value the trigger or a step gave of that kind, such
as the author of the trigger's message or the new member. Text from a
message, an answer or an assistant never becomes a target.

A message is not copied into the run: a step reads it when it needs it.
An edited message gives its new text, a deleted one nothing.

## Start a command workflow

Anyone who may post in the channel can start a workflow whose trigger is
a command, while it is on. Type its command in the message field, for
example `/standup all green`, and send it. The text after the command is
the run's input, which the steps read as the trigger's value
`trigger.text`. The run starts as you; what it posts appears as its
steps act.

When the workflow asks an agent, everyone sees your command as you typed
it, with your name. **What the workflow asked** under it opens the
question the agent got.

Typed in a thread, the run posts and asks there, unless a step's
**Thread** is **In the channel**. An agent it asks that is a member of the
channel reads that thread, so you can ask about what was said without
repeating it. One that is no member reads the command alone, unless the
channel lets it read more
([Decide what agents read in a channel](agents.md#decide-what-agents-read-in-a-channel)).

Typing `/` lists the channel's commands. A workflow's command is listed
with the workflow's name, after the built-in commands, those of
integrations and your assistant's. It shows the hint `[text]` when the
workflow reads an input. The list has the commands of the channel's own
workflows and of the workspace workflows its labels bring. A workflow
that is off, or paused in this channel, is not listed. Saving a
workflow refuses a command that another command already has: a
built-in command such as `/poll`, an integration's or an assistant's
such as `/ask`, or another workflow of this channel that is on. A
workflow that is off keeps its command, and turning it on again
refuses it while another command has it by then. An admin may later
register an integration's command with your workflow's command. Typing
it then runs the integration's command, and the workflow says so in the
channel's **Workflows**: **/\<command\> is now another command, such as
an integration's; this workflow no longer starts from it**. Choose
another command for it.

You can also start it from the workflow:

1. Open the workflow in the channel's **Workflows**.
2. Choose **Start**.
3. Optionally write an **Input**.
4. Choose **Start**. The run opens.

Agents start it with `runCommand`, `startWorkflowRun` or the MCP tool
`start_workflow`; an API key needs `workflow:read` to see the command
and `workflow:write` to start it. A command workflow always runs in the channel it was
started in: a channel's workflow in its own channel, a workspace
workflow in the labeled channel where you typed it.

## Read runs

Open a workflow to see its state (**On**, **Off** or **Paused**), whom it
**Acts for**, its **Version** and its **Latest runs**. Open a run to see
what **Started by**, when it started and ended, and each step with its
state. **Open message** jumps to what a step posted.

| Run state | Means |
|---|---|
| **Queued** | the workflow already has as many runs at once as allowed; this one starts when one ends |
| **Running** | a step is acting |
| **Waiting** | a step waits for an answer, a poll, a decision or a time; **Waits until** says how long at most |
| **Succeeded** | every step ended |
| **Failed** | a step failed; **Failed because** says why |
| **Canceled** | someone canceled it |
| **Skipped** | the workflow had used its runs for this hour |

Everyone in the channel sees runs and their states. Only the channel's
owners and admins see a run's data and its **Cost** (what its assistant
steps cost the channel), and only they act on runs: **Cancel run** ends a
run that has not ended, **Retry** goes on with a failed run from the step
that failed. A step that already posted does not post again.

A run that is still open after 30 days fails. When a run ends while a
step waits, by a cancel, a failure or its time, the step's buttons and
poll close and an agent's answer stops.

## Pauses

A paused workflow starts no new runs. **Paused because** says why, for
example:

| Reason | What happened |
|---|---|
| **Too many runs in a row failed.** | the channel's failed runs in a row before a pause |
| **Whom it acts for left or lost access.** | that person left the workspace or lost the channel |
| **Whom it acts for no longer reaches a place it uses.** | they left or lost a channel a step uses |
| **Its account is gone.** | an admin disabled the workflow's account |
| **Its agent is switched off or may no longer answer.** | someone disabled or deleted the agent, or the channel is archived |
| **Its agent is not a member of the channel where a step asks it.** | add the agent there, then enable the workflow again |
| **Assistants are off in the channel where a step asks one.** | the channel's settings turned them off |
| **Its agent reached a limit.** | a spending limit or billing refused the answer. An agent at its runs per hour only fails the run; the workflow stays on |
| **The workspace no longer allows a step's kind.** | an admin removed a kind of step from the policy |
| **A run held more data than allowed.** | a run passed the data limit |
| **What a connector step sends is too long to be shown for a yes.** | the call's inputs are longer than a message may be (40,000 characters) |
| **Whoever allows a connector step's call may not read the restricted data it sends.** | the run fills a data set that the workflow's owner does not see, or another run with such data started it |

The person it acts for is notified when it pauses and when a run fails,
once per cause and day. When that person left the workspace or the
channel, the workflow pauses at once and the channel's other owners are
notified.

To resume it, fix the cause and choose **Resume**. You then own it, and
it acts with your rights. A workflow whose account an admin disabled
resumes only after an admin enables the account again.

A workspace workflow (**via label \<name\>**) can pause in this channel
alone, for this channel's reason, while it runs in its other channels.
Only an admin resumes it here, with **Resume in this channel**.

**Turn off** stops new runs; open runs finish. **Delete workflow**
cancels its open runs and deletes its versions and runs.

## Limits and retention

Under the channel's workflows, **Workflow limits** shows what holds in
this channel: workflows in the channel, runs of one workflow per hour
and at once, failed runs in a row before a pause, depth of what runs
cause, steps per workflow, branches per parallel step, the shortest
schedule interval and the data per run. Each value holds within the
workspace's; an empty field follows the workspace. Everyone in the channel reads them; its owners and admins
change them. An archived channel's limits are read-only.

**Keep run data (days)** sets how long a run's data stays: the trigger's
values, answers and step results. Empty follows the channel's retention.
The shortest of the channel's retention, this period and the workspace's
period holds. After it, the run, its state, times and steps stay; its
data is gone, and a failed run can no longer be retried. A legal hold
keeps the data.

## Autonomy

A workflow's **Add to the record** steps write to the channel's record. Whether such
an entry counts at once or waits for a person follows the autonomy of
the channel it writes in (**Details → Settings → Autonomy**,
[Confirm decisions and action items](assistants.md#confirm-decisions-and-action-items)).

A workflow's own **Autonomy** is **Follows the channel** (the default) or
**Propose**. With **Propose**, what it writes waits until a person
accepts it, in every channel. The channel's owners and admins change it
with **Edit autonomy**. A message is posted either way, since it is how
a proposal reaches people.

## Workspace workflows in your channel

Admins can write a workflow for every channel with a label, such as
"customer" ([Workflows](../administer/workflows.md)). A channel's owners
put labels on it under **Details → Settings → Labels**.

Such a workflow is listed in the channel's **Workflows** with
**via label \<name\>**, and **Acts for** says **its own account**.
Everyone in the channel, its owners too, sees it and its runs, but only
admins change it or act on its runs. It runs in this channel with this
channel's limits, autonomy and retention, and the channel side pays for
its agent steps.

## Your own workflows

Under **Settings → Workflows** you keep workflows of your own, for
example a digest each morning or a reminder when someone posts a word.
Only you see them; admins do not. Guests have none. Choose **New workflow**; the editor is
the same as a channel's.

- **They act as you.** A workflow of your own posts, asks and runs polls
  as you, wherever you may post, your direct conversations too (not an
  end-to-end encrypted one). Every message it posts shows **by workflow
  \<name\>** next to your name, so people see that it was automation.
  Such a message starts no workflow. A reminder it sets for someone else
  shows you as who set it.
- **They name each place.** They have no channel of their own, so the
  trigger of a `message` or `member` workflow and every step that posts
  name their channel. They start on a schedule, on a message or a new
  member in a channel you read, or when you choose **Start**; a slash
  command belongs to a channel, so they have none.
- **You pay.** Their **Ask an agent** steps are paid by your personal AI
  budget and count toward your own runs per hour.
- **Limits and retention.** You keep at most 50 unless your admins set
  another number, and admins may turn people's own workflows off: then
  none is created, gets new steps, is turned on or runs, and you can
  still read, rename, turn off and delete yours. Their runs count with the
  workspace's limits, and their data follows the workspace's default
  retention.
- If you can no longer reach a channel a step posts in, or your account
  is disabled, the workflow pauses and you are told.

## Your data

Your export holds your own workflows with their steps, the workflows
that act for you, the versions you wrote and every run that names you:
runs you started, runs your message started, and runs of a `member`
trigger for you. When your account is erased, your own workflows and
their runs are deleted, the channels' workflows you owned pause, and your
id and what quotes you leave their runs.
