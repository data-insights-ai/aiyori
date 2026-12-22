# Agents

An agent is an account that works for people: it runs in Aiyori (with a
model, instructions and tools) or outside (an AI tool of a person or of
the organization that reaches Aiyori with its own keys). Workflows'
accounts and the system accounts of provisioning connections and meeting
feeds are no agents and are not listed here. Members
can ask an agent in a conversation it is not in ("mention without
membership") only where you allow it. How people use it:
[Agents](../use/agents.md).

**Administration → Agents** is the one page for all of them: the switch
and the caps below, one list of the organization's and people's agents
(each with where it runs, what it reads where it is no member, and its
owner), each agent with the settings of where it runs (a hosted one's
model and instructions, an outside one's keys and webhook) and its log,
and the log of every call. **New agent** first asks where it runs. Over
the API, `listAgents` gives an admin the same list and `createAgent`,
`getAgent`, `updateAgent`, `disableAgent` and `enableAgent` work on
either kind. The workspace's rules for agents (instructions, rules,
skills, connectors) and its AI providers are under **Administration →
AI**; an agent's own rules are in its dialog. Members find their own agents under
**Settings → Agents**; their API keys stay under **Settings → API keys**.

## Create and stop agents

1. **Administration → Agents**, tab **Organization**, choose **New agent**.
2. Choose where it runs: **In Aiyori** or **Outside**, then **Continue**.
3. For one in Aiyori, fill in its name, model and instructions and choose
   **Create agent**. For one outside, enter the **Name of the agent** and
   choose **Create agent**, then open it and choose **New key for** its name and pick what
   the key may do ([Build an agent](../build-an-agent.md)).

To stop an agent, such as a bot brought over from Mattermost, open it
and choose **Disable** with its name. An outside agent's keys end at
once and its messages stay; **Enable** brings it back, and it then needs
a new key. The tab **People's** lists the agents people made for
themselves: you can revoke their keys, disable them and enable them
again, but only their owner creates keys for them. An owner who disables
their own agent cannot enable it again and creates a new one instead.

Who may create an agent that runs outside for themselves is the rule
**Who may create agents that run outside (each person their own)**
([Workspace rules](rules.md)). Set to **Admins only**, people can no
longer create one, issue it a key, connect a tool to it or change its
webhook; the ones they have keep working with the keys and webhooks they
have. To stop one, disable it here.

## Turn mention without membership on or off

**Administration → Agents**, **People may ask agents where they are no
member** (or `updateAgentSettings`). It is off by default.

While it is on:

- an **outside agent** (one with a webhook whose owner opted in) can be
  asked in any conversation that allows it; a person's only where that
  person is a member, and only by that person unless they chose
  **Members of my conversations**. For the organization's outside
  agents an admin chooses **Nobody** or **Everyone** in the agent's
  **Mention without membership**. It reads the asking message, or more
  where a channel's owners or everyone in a direct conversation
  allowed it.
- an **assistant** that is no member of a channel can be asked there and
  reads the thread. The channel side pays, and it uses only the
  connectors allowed for that channel. A channel with assistants off
  admits none.

Each conversation can still turn it off for itself. An agent never reads
more than the person who asks, never an end-to-end encrypted
conversation, and a guest cannot ask an agent that is no member.

Turning it off ends every open call of an outside agent at once, and no
new call of an agent that is no member starts. Assistants in direct
messages answer as before: they need no switch.

Before you turn it on, know that members can then send what they read to
hosts that agents' owners chose. Aiyori shows each person that host
before their first call, and keeps the log below, but it cannot delete
what an outside agent received.

## Read the log

**Administration → Agents**, **Invocations** (or `listAgentInvocations`)
lists every call of every agent, newest first: the agent, who asked, the
conversation, how it was asked (mention, direct message, as a member, a
workflow, a slash command, an outgoing webhook), how many agents' messages led to it, what it read, the host,
how it ended and, for assistants, the cost. It never holds message text.
Over the API, `listAgentInvocations` filters by agent or conversation.

Who asked is kept for `AGENT_INVOCATION_RETENTION` (by default as long
as assistant runs), then forgotten, except in conversations under a
legal hold.

## Limits

Your operator sets how often agents may be asked per hour, per person
(`AGENT_INVOCATIONS_PER_ASKER_PER_HOUR`, default 30) and per conversation
(`AGENT_INVOCATIONS_PER_CHANNEL_PER_HOUR`, default 60), for every kind of
agent. **Administration → Limits** shows both with the askers and
conversations that asked most in the last hour (or `getAgentInvocationUse`). A delivery to an agent that is a member, an
outgoing webhook's firing and a slash command are not counted.
A chain of agents asking each other stops after 3.

## Stop agents in an emergency

The agents' log cannot be switched off. Instead:

- turn off mention without membership, above: every outside agent stops
  at once;
- switch off **integrations** under **Administration → Kill switches**:
  outside agents stop as well, and so do webhooks and slash commands;
- switch off **assistant** there: assistants stop answering.

Messages still post; a call that was refused shows **Unreachable** to
the person who asked. Details for operators:
[Agents](../../../deploy/OPERATIONS.md#agents) and
[Kill switches](../../../deploy/OPERATIONS.md#kill-switches) in the
operations guide.
