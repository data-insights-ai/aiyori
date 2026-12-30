# AI assistants for admins

For an admin or auditor who decides whether and how a workspace uses
AI. The steps are in the handbook: [AI](../how-to/administer/ai.md)
for admins, [Assistants](../how-to/use/assistants.md) for everyone.
Internals: [How assistants are built](assistants.md).

## What an assistant reads

An assistant is an account owned by the organization or one person. It
reads only what that account may read, at the moment it runs:

| Trigger | Reads |
|---|---|
| A mention in a channel or thread | that thread, or the channel. Only an assistant that is a member answers. |
| A mention in a direct conversation of people | that conversation or thread up to the message, while its answer is open. The assistant does not join; a guest cannot ask one. |
| A message in a person's direct conversation with the assistant | that conversation or thread |
| Observe mode in a channel | every new message of a person in that channel |
| An event rule from before 0.5.0 its upgrade has not copied into a workflow yet | the channel up to the message that fired the rule |
| A slash command (`/catchup`, `/summarize`, `/ask`, `/decisions`) or a translation | what the person who typed it may read |
| Writing with one's agent, in the message field or while editing one's own message | the text, and for a request in the person's own words or a suggested reply, the newest messages of the conversation as that person reads them. Never in an end-to-end encrypted conversation. |
| A follow-up or recurring task the assistant set | the thread it was set in, or the task's channel as the owner reads it |

The workspace search finds only messages everyone in the conversation
may read, in a public channel only public channels, for admins too.

Every run also reads the channel's record in effect, each entry marked
whether a person confirmed it or automation wrote it. A run for a person
reads their notes for their own assistant, which nobody else reads,
admins included.

## What goes to the AI provider

Each model call sends the instructions, the messages the run read (with
each named person's display name, title and last activity), a summary
of older messages, the record and notes, and the tool results.

File contents are not sent, only a file's name, type and size; a
skill's script can read the file in a sandbox, and its output is sent.

With observe mode on, every new message of a person in that channel goes
to the observer's provider. With the workspace search on, the text of
every message goes to the embedding model's provider once, and again
when it is edited.

## What Aiyori keeps, and for how long

| What | Kept |
|---|---|
| An assistant's answer in a conversation | as a message, under the channel's retention |
| The answer to a slash command or translation | in Redis for 10 minutes (by default) after its last change, or until the person closes it. Never a message. |
| A conversation's summary | until a message it covers is deleted, edited or expires |
| A run: trigger, who asked, payer, key, model, tokens, cost | who asked for 10 years (`ASSISTANT_RUN_RETENTION`) or until the account is deleted, then only the sums; a legal hold on its channel or its asker keeps who asked; the first retention sweep after the hold is released clears it for a deleted account. Never the text. |
| A tool call waiting for a yes | the rounds before it, until decided or expired (24 hours by default) |
| An answer being written | the rounds so far: its text, the tools' inputs and results, what they cost. A restart goes on after them. Dropped when the answer ends or begins to wait, or when the asker's account is deleted; if a run was cut off, by the sweep once `AI_STALE_ANSWER_AFTER` has passed since the last round, and after 7 days at the latest. |
| Vectors of the workspace search | derived from a message's current text; they go with it |
| Ratings, notes, a person's own assistants, keys, skills, connectors | personal data: in the person's export, deleted with the account |
| Audit entries | identifiers and names, never message text, tool input or results, or keys |

Retention and deletion: [ADR 0016](../adr/0016-retention-and-personal-data.md).

## Who pays and what limits apply

Provider keys belong to the organization, a channel or a person. The
billing policy decides which of them pay for which conversations
([Who pays](assistants.md#who-pays)). Only a key of the assistant's
provider pays; without one, the answer closes naming the missing key,
and no other model answers in its place.

A key may have a monthly limit in US dollars; an organization key also
has a limit per person. A model without a known price is refused under
a limit. Only the spend so far is checked before a call, so answers
running at the same time can pass a limit together. Each person starts
at most 30 runs an hour by default; observe mode and event rules have
caps per channel and hour.

**AI providers and usage** shows the cost by person, channel or model,
and each provider's key by its last four characters only;
**Administration → Limits** shows every limit beside its use. Defaults:
[Configuration](../reference/configuration.md).

## What an assistant does on its own

Without asking, an assistant may:

- reply and react in the conversation that started it;
- read the thread, search the workspace and read approved skills;
- set a reminder for the person who asked, never for anyone else;
- propose record entries, which a person confirms or rejects;
- show buttons and a form on its own answer;
- call a connector tool its server marks as read-only.

It waits for the yes of the person who asked before it:

- sets a recurring task, or a follow-up outside a direct conversation;
- calls a connector tool that is not marked read-only;
- hands a task to an outside agent;
- opens a web page the person did not name, or types into a page;
- uses the browser, the web or a connector after reading any tool
  result, or in a conversation where others wrote, for more than the
  person's own words;
- runs a command with internet;
- lets a skill's script read the conversation through the API;
- does anything an AI rule marks as needing confirmation.

A person may give a lasting yes within the levels the organization
allows ([Trust rules](../explanation/trust-rules.md)).

A run nobody waits on (observe mode, an event rule, a workflow's
assistant step, a slash command, a due follow-up) refuses such a call.
Observe mode and event rules get no writing tool. A workflow's assistant
step gets one only where a rule for named recipients or sites marked
"also unattended" lets it run, the workflow owner's while the
organization allows such rules, or the organization's own.

**Rules** allow, deny or require a yes for a tool or a target, and hide
or cut text in tool results. Admins set the organization's, which apply
first and which no other rule lifts; a channel's owners set the
channel's, each person their own.

## What an assistant never does

- It never acts outside the conversation of its trigger.
- It never reads end-to-end encrypted conversations
  ([ADR 0006](../adr/0006-end-to-end-encryption.md)).
- It never starts another assistant: an assistant's message asks none.
- It never sees a provider key or a connector's credentials.
- It never uses another person's connector sign-in: a run uses only those
  of the person who asked. In a channel, an answer that read through them
  waits until that person posts it
  ([Connectors](connectors.md)).

Prompt injection: everything a run reads goes to the model as data,
never instructions. Besides the rules above, these checks do not rely
on the model:

- code reads the observer's choice as nothing, a reaction or a reply;
- links to messages in an answer are checked again for its readers;
- scripts, commands and the browser run in a sandbox, with a proxy that
  applies the rules to every host; a command without the web switch
  has no network;
- a workspace's files belong to one conversation.

Every tool call is in the audit log.

## Turning AI off

| Scope | How |
|---|---|
| One channel | the channel's **Assistants** setting **Off: no AI in this channel**: no mention, observing or slash command there |
| One assistant | an admin or its owner disables it on **Agents**; its API keys end at once |
| The workspace search | **Workspace search** **None: find by words alone**; no message goes to an embedding model |
| The whole workspace | **The organization pays everything** with no organization key; on a test host also an empty `AI_ORGANIZATION_KEY` |

Observe mode is off unless an admin turns it on for a channel; only
admins set a channel's assistant mode.
