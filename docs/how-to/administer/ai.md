# AI

**Administration → AI** is one section with a page each: **Rules for
agents**, **Connectors** (the catalog and the organization's sign-ins),
**AI providers and usage** and **Templates**. The workspace's assistants are on
**Administration → Agents** ([Agents](agents.md)), every limit on what
agents use on **Administration → Limits**. A channel's own rules for
agents and AI providers are on the channel's **Details → Agents**, an
agent's own rules in its dialog under **Rules for** its name.

## Choose who pays

1. Go to **Administration → AI → AI providers and usage**.
2. Under **Who pays**, choose **Edit** and pick a **Billing policy**:
   - **The organization pays everything**.
   - **Channels and people pay their own**: a channel's AI providers
     pay for mentions there; each person's pay for their own questions.
   - **Channels pay, else the organization; people pay their own**.
3. Choose **Save the policy**.

## Add AI providers

An AI provider is the organization's, a channel's or a person's
account at a model provider, with its API key.

1. On the same page, under **The organization's AI providers**, choose
   **Add AI provider**.
2. Choose the **Provider** and paste its **API key**.
3. Optionally set a **Monthly limit in US dollars** and a **Limit per
   person in US dollars**.
4. Choose **Add AI provider**.

## Read and set the limits

**Administration → Limits** holds every limit on what agents use, each
with what the busiest used of it:

- **Agent invocations**: how often one person and one conversation may
  ask agents of every kind in an hour, with the askers and conversations
  that asked most in the last hour.
- **Runs per person**: how many runs of agents in Aiyori one person
  starts in an hour, with the people who started most.
- **Money per person**: each AI provider's limit per person, what people
  spent this month, and **Personal limits**: to give one person another
  limit, choose **Set a limit**.
- **Workflow runs**: how many runs one workflow starts in an hour and
  keeps open at once, with the workflows that ran most; they are changed
  in the workflows' policy.

The operator sets the hourly limits in the configuration
([Configuration](../../reference/configuration.md)).

**Usage** shows what every answer used and cost, by person, conversation
or model.

## Create assistants for everyone

1. Go to **Administration → Agents** and choose **New assistant**.
2. Enter a **Name**, choose a **Model** and write the **Instructions**:
   what it should do and how it should answer.
3. Choose **Create assistant**.
4. Add it to channels like a person.

An assistant reads the calendar, Drive and mail of the person who asks,
from the Google accounts that person connected under **Settings →
Connectors** and only what they allowed there. There is nothing to
turn on per assistant; to turn Google off for everyone, open Google under
**Administration → AI → Connectors**. It reads them
in direct messages, mentions and help with writing alike. In a channel, the
person who asked confirms each read of their calendar, Drive or mail
before the assistant goes on, and the answer names what it read.

To keep an assistant to some connectors, choose **Edit** in its
settings, turn on **Limit the connectors it may use** and pick them.
Without a limit it may use every connector the person who asks
connected; with one, only those, and never more than that person
connected or the rules allow. When someone asks it for another, it says
that its owner limited it.

To have one assistant answer `/catchup`, `/ask` and the other slash
commands, choose **Make** its name **the default for slash commands**.

Before you change an assistant's instructions, save example questions
and choose **Compare versions** to see how old and new answer them.

The same page lists the assistants people created for themselves.

## Let an assistant work with files and the web

Three switches in an assistant's settings give it more than words.
Each is off for a new assistant.

- **May keep files and run commands** gives it a workspace per thread
  and per direct conversation: it writes, edits and searches files
  there, attaches them to its answers and runs shell commands over them
  in an isolated sandbox without network. The files are kept for seven
  days after the conversation last used them, at most 25 MB per
  workspace. Commands need the sandbox servers (`SANDBOX_URL`).
- **May read the web** lets it read public web pages as text and search
  the web, and lets its commands reach the internet where internet
  sandboxes run; each such command waits for the person's yes. It asks the person before it opens a page their message
  did not name or after it has read anything else. Searching needs an
  Anthropic model or a search server your operator configured
  (`AI_WEB_SEARCH_URL`).
- **May use a browser** opens pages in a full browser and takes
  screenshots.

To stop all of it for everyone, add an organization rule under
**Rules for agents**: deny `run`, `write_file`, `web_fetch` or `web_search`, or ask
to confirm them. Rules can also match where a call goes:
`workspace/<path>`, `run/internet`, `web/<host>` or `web/.<domain>`
(every host of a domain) and `web-search`. Every call is in the audit
log.

## Set instructions for every assistant

Rules that hold for every assistant, such as a tone, what never to
share or whom to send people to, are set once for the organization.

1. Go to **Administration → AI → Rules for agents**.
2. Under **Instructions for every assistant**, choose **Edit
   instructions** and write them, at most 20,000 characters.
3. Choose **Save instructions**. Leave the field empty to remove them.

Every assistant follows them from its next run on: answers, mentions,
observing, workflows, meetings, follow-ups, tasks, slash commands and
the comparison of versions. They come after Aiyori's own rules and before
each assistant's instructions, which may refine them but never override
them. Members see them on **Settings → Agents** and cannot change
them. Each change goes to the audit log, with the length of the new text,
not the text.

## Search by meaning

Assistants and `/ask` find messages by what they mean, not only by
their words.

1. On **AI providers and usage**, under **Workspace search**, choose **Change
   the model**.
2. Pick an **Embedding model** and choose **Save the model**.

Changing the model processes every message again, which costs as much as
a mention in its channel.

## Say who applies and writes templates

A template sets up an assistant for one use
([Set up an assistant from a template](../use/assistants.md#set-up-an-assistant-from-a-template)).
Everyone but guests may apply and write them, each with their own rights.
To change that:

1. Go to **Administration → AI → Templates** and choose **Edit**.
2. Choose who applies templates, who writes them for themselves and who
   writes them for everyone.
3. Under **Offered templates of Aiyori**, clear the ones nobody should
   apply. What was applied from them stays.
4. Set the limits: how many templates a person and the workspace have,
   and how large one is.
5. Choose **Save**.

You may change and delete every template the workspace sees. A template
someone wrote for themselves is theirs alone: no admin sees it.

## Rules for agents

**Rules for agents** is one page per scope, each with what comes before
it: the workspace's under **Administration → AI** (its instructions,
rules, skills and connectors), a person's own under **Settings → AI**, a
channel's on its **Details → Agents** and an agent's in its dialog.
Aiyori's own rules come first, then the workspace's, then a channel's or
the asking person's, then the agent's own.

- **Rules** allow, deny or ask to confirm the tools assistants call,
  hide text that matches a pattern, and cut long results. The
  organization's rules apply first, everywhere; a channel's rules are on
  its **Details → Agents**. An assistant asks the person before it changes
  something in their Google account (an event, a file, a document, a
  mail). **Run without asking**, a rule of the organization only, lets the
  tools it names (`calendar_*`, `my_mail_modify`; at least one, never a
  bare `*` for all) run without that question; a deny or confirm rule
  still applies, and a mail or an invitation is still confirmed when the
  assistant read something in the same answer, which could have told it
  to send that on.
- **Skills** add knowledge and scripts. The organization's skills apply to
  every assistant.
- **Connectors** are outside services assistants may use. Only a service
  in the **Connector catalog** can be added anywhere.

How assistants decide what to read and do is in
[AI assistants for admins](../../explanation/assistants-for-admins.md).
