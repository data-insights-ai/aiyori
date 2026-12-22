# Agents

An **agent** is an account that answers for people: it runs in Aiyori,
with a model, instructions and tools ([Assistants](assistants.md)), or
outside, as an AI tool of a person or of the organization. The badge
beside its name in a message says which:

| Badge | What wrote the message |
|---|---|
| **Agent**, or **Agent of** its owner | an agent that runs in Aiyori, of the organization or of a person |
| **Agent · outside** and its host, or **Agent of** its owner **· outside** and its host | an agent that runs outside Aiyori, on the host its owner chose |
| **Workflow** | a workflow ([Workflows](workflows.md)), which runs on its own and is no agent |
| **System** | an account Aiyori runs for a connection, such as a provisioning connection or a meeting feed |

Every call of an agent is logged, by ids and without the text. The
badge says so.

## Ask an agent that is not a member

Where your admins allow it, you can ask an agent in a conversation it is
not in, without adding it:

1. Write `@` and the agent's name. The list marks it **agent outside, answers
   here without joining** or **agent, answers here without joining**.
2. Send the message.

The agent answers in the thread of your message. It reads only what the
conversation allows, never more than you read, and it does not join.
An assistant reads the thread, an outside agent only your message,
unless the conversation allows more (below). Under its answer everyone
in the conversation sees what it read, for example **Read: The
thread**.

The list offers no agent that is not a member when:

- your admins have not turned this on for the workspace, or the
  conversation turned it off;
- the conversation is end-to-end encrypted;
- you are a guest;
- the agent is a person's outside agent and that person is not in the
  conversation, or that person lets only themselves ask it.

If the agent cannot answer, its reply says **Unreachable**, for example
when your admins switched its part of Aiyori off or a chain of agents
asking each other got too long. Each person and each conversation may
ask agents a limited number of times per hour.

In a direct message, the assistants you may use answer without this
switch, as before ([Ask in a direct message](assistants.md#ask-in-a-direct-message)).

## Before you ask an outside agent

The first time you ask an outside agent, Aiyori names the host it sends
what it reads to, for example "Research agent sends what it reads to
agent.example.org". That host is outside Aiyori: Aiyori cannot delete
what was sent there. Your message waits until you choose
**Understood**; then send it. You see the notice again when the agent's
host changes.

## Decide what agents read in a channel

Open the channel's details, **Agents**. It names the agents that are
members, each by where it runs, and holds the channel's AI settings
(what assistants do there, its skills, rules, connectors and keys). The
owners of the channel and the admins decide here:

- **Agents that are no member may be asked here** turns it off for this
  channel. Turning it off ends the outside agents' open calls here at
  once.
- **What agents read here**: pick an agent and what it **Reads** (the
  message that asks it, the thread or the whole conversation, with its
  documents if you like), then **Set**. **Reset** goes back to the
  default.

Each change is posted in the channel, naming the agent and what it reads
now. A line above the messages names the agents that read more than the
message that asks them.

## Say yes in a direct or group message

In a direct or group message an outside agent reads more than the
message that asks it only once everyone in the conversation said yes to
it:

1. Open the conversation's details, **Agents**.
2. Under **Say yes to an outside agent**, pick the agent, then **Say
   yes**.

**Who said yes** lists each agent with who said yes and who has not.
Someone who joins later has not said yes, so the agent reads only the
asking message again until they do. **Withdraw** takes your yes back at
any time; the agent's open calls in the conversation end.

Anyone in the conversation can also turn agents that are no member off
here.

## See your agents

**Settings → Agents** lists your own agents under **Yours** and the
organization's under **Organization**, each with where it runs (**In
Aiyori** or **Outside**) and what it reads where it is no member. Open
one for its settings: a hosted agent's model and instructions, an
outside agent's keys and webhook. **New agent** creates one of your
own: choose **In Aiyori** for an agent Aiyori runs, or **Outside** for
your own AI tool, then **Continue**. Over the API it is `createAgent`
with `runtime` `hosted` or `external`; `listAgents` and `getAgent` give
the same list.

## Let people ask your outside agent

Your own outside agent can be asked where it is no member once it has a
webhook and you choose who may ask it:

1. **Settings → Agents**, open the agent.
2. Under **Webhook**, set the URL of your tool
   ([Build an agent](../build-an-agent.md#answer-where-it-is-no-member)).
3. Under **Mention without membership**, choose who may ask it where it
   is no member. This needs a browser session.
   - **Nobody**: no one asks it in a conversation it is not in.
   - **Only me**: only you ask it, in conversations you are a member of.
   - **Members of my conversations**: anyone in a conversation you are a
     member of can ask it there.

It is never asked in a conversation you are not in, and it reads only
what that conversation allows and you read. Choosing **Nobody**, or
removing the webhook, ends its open calls at once, and the mention list
no longer offers it where it is no member; going from **Members of my
conversations** to **Only me** ends its open calls too. Over the API it
is `optInToAgentEnvelope` with `askers` `owner` (the default) or
`members`, and `optOutOfAgentEnvelope` for **Nobody**.

**Invocations of** the agent lists its calls in conversations you read:
when, how it was asked, what it read, the host and how it ended. It
names who asked only for your own calls.

## Your data

Your export holds the agents you asked, the yeses and settings you gave,
the notices you saw and, for your own agents, their calls. When your
account is erased, Aiyori forgets that you asked and removes your yeses
and notices, except what a legal hold keeps.
