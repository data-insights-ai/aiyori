# Trust rules

The decision is part of [ADR 0040](../adr/0040-agents.md); this page holds how it works and why.

By default an assistant asks before every writing tool and every
outbound call after a tool result ([Agent tools and sandbox](../explanation/agent-tools.md)), which tires people out. A
person may take the risk; Aiyori adds countermeasures and does not
refuse what the person allowed, as comparable assistants do.

## Levels

A confirmation offers, besides yes and no, within the organization's
caps:

1. **Ask** (default).
2. **Allow for this conversation**: this tool, here.
3. **Always allow for this target**: `mail:ann@example.com`,
   `mail:@example.com`; `host:example.com`, `host:*.example.com` (one
   label below), `host:**.example.com` (all below); `folder:<id>`,
   `file:<id>`. A call passes only when every destination matches; one
   with none never does.
4. **Always allow this tool**.
5. **Always allow all outbound tools**, with a warning, for 30 days.

A choice is a **personal rule**: a rule hook of the person's scope with
action `trust`, valid wherever they ask, revoked in Settings → AI; a
conversation's rule only by a member. Admins write organization `trust`
rules and `deny` rules on destinations in the same chain. Any active
deny (or an allow that leaves the call out) wins over every trust, a
`confirm` rule always asks, and among trust rules the most specific
lifts: target, conversation, tool, all.

An `allow` rule passes only what it names, and a call that acts on
several places only when it names each: every recipient, host, folder
and file, every workspace file, and every channel besides the run's own.
A host is named by `host:`, `web/` or `browser/`. What names the call as
a whole (its tool, its skill, the run's channel) stands for the places of
a kind the rule names none of: a rule whose only target is the tool
`my_mail_send` allows a mail to anyone; with `mail:@example.com` beside
it, only to that domain. `deny` and `confirm` rules apply as soon as one
place matches.

## What always asks

Unless an organization `trust` rule names the guarded action
(`guards`), even level 5 asks for: credentials typed in the browser,
sharing to the public or outside the organization, permanent deletion
(a module's declaration or `destructiveHint: true`), payments, and
spreadsheet formulas (`formulas` of `sheets_edit` and
`drive_create_file`). `ask_person`, a script reading the conversation
with a key, a document an assistant creates in another conversation
(`create_document_in_channel`), and a task others read always ask; so does a
`propose_skill` that tells people outside the conversation, whatever
the rules.

## Countermeasures

Each failure asks the person; none refuses.

1. **Taint.** A call after any tool result in the answer is tainted,
   and so is every call of a run whose context holds text the asker did
   not write (`reading.Material.Foreign`: another person's, a service
   account's or webhook's message, a relayed copy, a file someone else
   posted, a summary of a conversation other than the asker's direct one,
   a record entry someone else asked for or confirmed, a task's channel,
   what a trigger or an earlier step delivered to a workflow's step,
   someone else's answer to a form),
   unless every destination is known and every text of its input (and
   every name its schema does not declare) is a piece of the asker's own
   words as written, on word boundaries (a letter, digit, mark, `_` or a
   `.` inside a token continues a word), at least three characters, each
   once, with at most ten texts, names, lists and objects in the whole
   input and no empty list or object (`trust.Named`). The assistant's
   own answers, the asker's own files and notes are not foreign; a woken
   run's follow-up or task text counts as their words only when the
   person set it or confirmed the call that set it in a card
   (`wakes.Wake.ConfirmedBy`), never when a rule let it through or nobody
   was asked. A slash command reads others' messages,
   so its calls are tainted the same way.
2. **Destination check**, without a model. A destination is *known*
   when it is in the person's own words in this answer (compared as one
   normalized value, IDNA included) or matched by an allowlist rule;
   otherwise *new*, also a URL only a tool result named. Implicit
   recipients (a thread's people, an event's attendees) are named by the
   module (`module.AssistantRecipients`); if it cannot, the call counts
   as reaching unknown outside people, which no target rule lifts. A
   value without a comparable form refuses the call.
3. **Judge.** A tainted call with a new destination under a level 2, 4
   or 5 rule goes to a judge model first. It sees only the person's
   words and the call's tool and input, and denies a call that does not
   serve the request or sends data elsewhere; a denial asks with its
   reason, and three in a row make the rest of the answer ask. It runs
   on the run's provider, model and payer, within 4000 characters of
   request, 8000 of input and 200 tokens of verdict, and cannot be
   switched off. Also judged: a command with internet under level 2, 4
   or 5 on every call, and a tainted level-3 call whose URL has a path
   or query. A typing browser call names a form, which no level-3 rule
   covers.
4. **Rate caps** per rule: calls and outside recipients per hour, a
   person's never above the organization's. A call is counted as it is
   let through, under the rule's lock; past the cap, or when counting
   fails, it asks.
5. **Unattended runs** (task, follow-up, schedule) use only level-3
   rules marked "also unattended", where the organization allows it,
   one for each destination of a call; otherwise the call is refused
   and a mail stays a draft. Such a run decides each write under the
   organization's policy as it is at that moment. An assistant
   step of a workflow is such a run: its owner, for a workspace
   workflow the admin who enabled the version, wrote the step (ADR
   0037). Runs nobody asked for (observe, event rules) get no writing
   tool.

## Writes inside the conversation

`propose_entries`, `create_document`, `open_channel_document` and
`edit_document` change only
the conversation's own record and documents, marked with their `by`,
shown in its history and undone in one action ([Record, documents and polls](../explanation/documents-and-polls.md)). They are not
writing tools in the sense above: they ask nobody, follow the channel's
autonomy instead of these levels, and run in unattended runs where the
trigger offers them. An edit that adds a URL or mention appearing only
in text no person who may edit the document wrote (a webhook's message,
a message relayed from a shared channel, a file, a tool result, an
assistant's own earlier output) becomes a proposal that names its
source.

## Admin caps

`getAgentTrustPolicy` and `setAgentTrustPolicy` hold the highest
level per tool group (calendar, Drive, documents, mail, web, browser,
sandbox, connectors, skill proposals; a tool without a group gets the
lowest level set), blanket rules, mail only to own domains, the
lifetime of personal rules, default rate caps, and unattended use. A
personal rule beyond the caps lifts nothing and is not offered.
Organization rules are not capped.

## Creation, audit and receipts

A trust rule creates access, so only a browser session creates one
(`createAgentHook` with `trust`, a decision with `always`). The
same holds for everything else that lets assistants do more on their
own: removing any other rule (`deleteAgentHook`) and a policy that
allows more than the one it replaces (`setAgentTrustPolicy`). An
API key may list and revoke trust rules, add other rules and narrow the
policy (ADR 0009).

A key approves a single call (`decideAgentConfirmation` with
`confirm: true`, an A2A or AG-UI answer) only with the scope
`assistant-confirmation:write` on top of `assistant:write`, which is in
no starting point of the key dialog: the person grants it
knowingly, under a warning, so an MCP or A2A agent can carry their yes.
With it, the agent that asked can approve its own assistant's calls,
and a confirmation then guards against nothing an injected agent does;
without it, the call waits for the person. Refusing a call and
answering a question (`ask_person`) need only `assistant:write`: neither
lets the assistant do more. Refusing a key the
confirmations of runs it started itself was weighed and left out: an
agent carries its person's yes exactly for the runs it started, so the
rule would break the one use the scope exists for, and an agent with a
second key of the same person would pass it anyway. The scope adds no
power beyond the key (the run's tools act as the asker, within the
key's scopes and the grant), and the api runs a confirmed write only on
a decision its own operation recorded, for that call, once. The api also
counts every call a trust rule lets run against the rule's hourly caps;
only it writes that count. Of a module tool's write, what stays with the
work role is the judge: only the work role knows what the run read
before, so a work role that is taken over can skip the judge for a call
to a new destination after reading something, within the rule's level
and caps. The work role's own tools (web, browser, sandbox, connectors)
run in the work role, so every check on them stays its own.
Changes are `assistant.hook.changed` on the person's topic.
`assistant.tool_called` records the decision's source, taint, known or
new destinations, the judge's verdict (its reason only on the card) and
the rule's hourly count. A
call a rule let run shows a receipt with a button that revokes the rule;
others in the conversation see only that a rule allowed it.

## Consequences

- A tainted call can still carry data to an allowed destination;
  level-3 rules and rate caps bound that, receipts and audit show it.
- The judge costs one small model call per judged call, paid by the run.

## Alternatives weighed

- **Keep refusing after a tool result**: takes the choice from the
  person.
- **A judge on every call**: cost and latency where the destination is
  known.
- **A separate permissions table**: a second mechanism; as a hook,
  deny-wins and audit stay one path.
- **Rules created by API keys**: the first thing an injected agent
  would do.
