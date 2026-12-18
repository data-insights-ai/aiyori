// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { mockCommandAssistant } from '../../assistant/mocks/assistants';
import { addMessage, me, state as chat } from '../../chat/mocks/chatState';
import { addPoll } from '../../chat/mocks/formState';
import { streamCommandAnswer } from '../../assistant/mocks/commandAnswers';
import { mockGifsOn } from '../../gifs/mocks/gifs';
import { mockMeetOn } from '../../meetings/mocks/calls';
import { mockRunWorkflowCommand, mockWorkflowCommandsIn } from '../../workflows/mocks/runs';
import { bindMockOtherCommands } from '../../workflows/mocks/workflowState';
import { http } from '../../../mocks/http';
import { bearerAfter } from './bearer';
import { addCommand, integrations, logDelivery, secret } from './integrationState';
import { mockRealtime } from '../../../mocks/realtime';
import { deliveryPage, integrable, mayManage } from './webhooks';
import { problem } from '../../../mocks/problem';

type Command = components['schemas']['Command'];
type CommandResult = components['schemas']['CommandResult'];
type SlashCommand = components['schemas']['SlashCommand'];

// Slash commands as the server runs them: the built-ins (/topic only for
// a channel's owners and admins, /gif while GIF search is on, /meet while
// Google Meet is set up), then the registered ones, which are not
// in direct or encrypted conversations, then the personal ones of the
// caller's assistant, outside encrypted conversations, then the
// channel's command workflows, whose run starts. /deploy answers
// publicly as its account, /weather privately.

const builtins: Command[] = [
  {
    name: 'gif',
    description: 'Find a GIF for your message.',
    argumentHint: '<search>',
    source: 'builtin',
  },
  {
    name: 'shrug',
    description: 'Posts your message followed by ¯\\_(ツ)_/¯',
    argumentHint: '[message]',
    source: 'builtin',
  },
  {
    name: 'me',
    description: 'Posts an action in italics',
    argumentHint: '<action>',
    source: 'builtin',
  },
  {
    name: 'meet',
    description: 'Starts a video call and posts its link',
    argumentHint: '[title]',
    source: 'builtin',
  },
  {
    name: 'poll',
    description: 'Start a poll.',
    argumentHint: 'Question | Option | Option',
    source: 'builtin',
  },
  {
    name: 'remind',
    description: 'Sets a reminder for you',
    argumentHint: 'me <what> at 15:30 | in 20 min | tomorrow',
    source: 'builtin',
  },
  {
    name: 'topic',
    description: 'Sets the channel topic',
    argumentHint: '<text>',
    source: 'builtin',
  },
];

const personal: Command[] = [
  {
    name: 'catchup',
    description: 'Catch up on what you have not read here, privately.',
    argumentHint: '',
    source: 'assistant',
  },
  {
    name: 'summarize',
    description: 'Summarize a period here, privately.',
    argumentHint: '<today|12h|7d>',
    source: 'assistant',
  },
  {
    name: 'decisions',
    description:
      "Propose the decisions, open questions and action items here for the channel's record.",
    argumentHint: '',
    source: 'assistant',
  },
  {
    name: 'ask',
    description: 'Ask about the last 30 days here and the rest of the workspace, privately.',
    argumentHint: '<question>',
    source: 'assistant',
  },
];

// Neither offered nor run where the assistant mode is off (problem off).
function personalIn(channelId: string): Command[] {
  const channel = chat.channels.find((c) => c.id === channelId);
  return channel &&
    !channel.encrypted &&
    channel.assistantMode !== 'off' &&
    mockCommandAssistant(me())
    ? personal
    : [];
}

// A channel's workflow whose command an integration registered later
// says so, as the server marks it.
bindMockOtherCommands(() => integrations.commands.map((c) => c.name));

function commandsIn(channelId: string): Command[] {
  const all = [
    ...ownCommandsIn(channelId),
    ...personalIn(channelId),
    ...(integrable(channelId) ? mockWorkflowCommandsIn(channelId) : []),
  ];
  return all.filter((c, i) => all.findIndex((o) => o.name === c.name) === i);
}

function ownCommandsIn(channelId: string): Command[] {
  const own = builtins.filter(
    (c) =>
      (c.name !== 'topic' || mayManage(channelId)) &&
      (c.name !== 'gif' || mockGifsOn()) &&
      (c.name !== 'meet' || mockMeetOn()),
  );
  if (!integrable(channelId)) return own;
  const registered = [...integrations.commands]
    .sort((a, b) => a.name.localeCompare(b.name))
    .map(({ name, description, argumentHint }) => ({
      name,
      description,
      argumentHint,
      source: 'integration' as const,
    }));
  return [...own, ...registered];
}

/** Posts a command's public answer and its realtime event. */
function post(channelId: string, authorId: string, markdown: string, threadRootId?: string) {
  const m = addMessage(channelId, authorId, markdown, threadRootId ? { threadRootId } : {});
  mockRealtime.emit(`channel:${channelId}`, {
    type: 'message.posted',
    channelId,
    messageId: m.id,
    ...(threadRootId ? { threadRootId } : {}),
  });
  return { visibility: 'public' as const, messageId: m.id };
}

// A shrug in Markdown: the backslash and the underscores escaped.
const shrug = '¯\\\\\\_(ツ)\\_/¯';

function runBuiltin(channelId: string, name: string, args: string, thread?: string) {
  // The browser sets a reminder through POST /reminders and starts a call
  // through createMeetingCall; run here they are refused.
  if (name === 'remind' || name === 'gif' || name === 'meet') return undefined;
  if (name === 'shrug') return post(channelId, me(), `${args} ${shrug}`.trim(), thread);
  if (name === 'poll') return postPoll(channelId, args, thread);
  if (args === '') return undefined;
  if (name === 'me') return post(channelId, me(), `_${args}_`, thread);
  const channel = chat.channels.find((c) => c.id === channelId);
  if (channel) channel.topic = args;
  mockRealtime.emit(`channel:${channelId}`, { type: 'channel.updated', channelId });
  return { visibility: 'public' as const };
}

/** /poll's question and options, parted by "|", with the defaults; fewer
 * than two options, more than the workspace's 20 or one twice are
 * refused. */
function postPoll(channelId: string, args: string, thread?: string) {
  const [question = '', ...rest] = args.split('|').map((p) => p.trim());
  const options = rest.filter((o) => o !== '');
  if (question === '' || options.length < 2 || options.length > 20) return undefined;
  if (new Set(options).size !== options.length) return undefined;
  const result = post(channelId, me(), question, thread);
  addPoll(result.messageId, question, { options });
  return result;
}

/** today, Nh or Nd, at most 30 days. */
function validPeriod(args: string): boolean {
  if (args === 'today') return true;
  const m = /^([1-9]\d{0,3})([hd])$/.exec(args);
  return m !== null && Number(m[1]) * (m[2] === 'd' ? 24 : 1) <= 30 * 24;
}

// A personal command in a channel whose assistant mode is off: refused.
function offIn(channelId: string, name: string): CommandResult | undefined {
  const channel = chat.channels.find((c) => c.id === channelId);
  const assistant = mockCommandAssistant(me());
  if (channel?.assistantMode !== 'off' || !assistant || !personal.some((p) => p.name === name))
    return undefined;
  return { visibility: 'private', assistantId: assistant.id, markdown: '', problem: 'off' };
}

// What the caller's assistant answers, only to them and streamed; a
// period it cannot read is refused as the server refuses it.
function runPersonal(name: string, args: string): CommandResult | undefined {
  const assistant = mockCommandAssistant(me());
  if (!assistant) return undefined;
  if (name === 'summarize' && !validPeriod(args)) return undefined;
  if (name === 'ask' && args === '') return undefined;
  const markdown = {
    catchup:
      '- **Release Helper** tagged the release candidate.\n- You were asked to check the notes.',
    summarize: `Since ${args}: the release moved to Friday; the notes are open.`,
    decisions: 'Proposed 2 entries for the record; people here confirm or reject them.',
    ask: `From what I can read here: the release is on **Friday**.`,
  }[name];
  return {
    visibility: 'private',
    assistantId: assistant.id,
    answerId: streamCommandAnswer(assistant.id, markdown ?? ''),
  };
}

function runRegistered(channelId: string, command: SlashCommand, args: string, thread?: string) {
  logDelivery(integrations.commandDeliveries, command.id, 'delivered');
  if (command.visibility === 'private')
    return {
      visibility: 'private' as const,
      markdown:
        command.name === 'weather'
          ? `**${args || 'Vienna'}**: 12 °C, light rain`
          : `/${command.name} answered.`,
    };
  const answer =
    command.name === 'deploy'
      ? `Deploying \`main\` to **${args || 'staging'}** …`
      : `/${command.name} ran.`;
  return post(channelId, command.accountId, answer, thread);
}

const runHandler = http.post(
  '/channels/{channelId}/commands',
  async ({ params, request, response }) => {
    const { channelId } = params;
    if (!chat.members.get(channelId)?.has(me()))
      return response('default').json(problem(403), { status: 403 });
    const body = await request.json();
    const args = (body.arguments ?? '').trim();
    const thread = body.threadRootId;
    const off = offIn(channelId, body.name);
    if (off) return response(200).json(off);
    if (!commandsIn(channelId).some((c) => c.name === body.name))
      return response('default').json(problem(404), { status: 404 });
    const source = commandsIn(channelId).find((c) => c.name === body.name)?.source;
    const registered = integrations.commands.find((c) => c.name === body.name);
    const result: CommandResult | undefined =
      source === 'assistant'
        ? runPersonal(body.name, args)
        : source === 'workflow'
          ? mockRunWorkflowCommand(channelId, body.name, args)
          : registered
            ? runRegistered(channelId, registered, args, thread)
            : runBuiltin(channelId, body.name, args, thread);
    return result
      ? response(200).json(result)
      : response('default').json(problem(422), { status: 422 });
  },
);

const commandsChanged = () => {
  mockRealtime.emit('public-channels', { type: 'commands.changed' });
};
const findCommand = (id: string) => integrations.commands.find((c) => c.id === id);

const slashCommandHandlers = [
  http.get('/slash-commands', ({ response }) =>
    response(200).json({
      items: [...integrations.commands].sort((a, b) => a.name.localeCompare(b.name)),
    }),
  ),
  http.post('/slash-commands', async ({ request, response }) => {
    const body = await request.json();
    if (!/^[a-z][a-z0-9-]{0,31}$/.test(body.name) || builtins.some((b) => b.name === body.name))
      return response('default').json(problem(422), { status: 422 });
    if (integrations.commands.some((c) => c.name === body.name))
      return response('default').json(problem(409), { status: 409 });
    const bearer = bearerAfter(false, undefined, body.url, body.bearerToken);
    if (typeof bearer !== 'boolean')
      return response('default').json(problem(422, bearer.refused), { status: 422 });
    const command = addCommand(body, undefined, bearer);
    commandsChanged();
    return response(201).json({ command, secret: secret() });
  }),
  http.patch('/slash-commands/{commandId}', async ({ params, request, response }) => {
    const command = findCommand(params.commandId);
    if (!command) return response('default').json(problem(404), { status: 404 });
    const { bearerToken, ...change } = await request.json();
    const bearer = bearerAfter(
      command.bearerTokenSet,
      command.url,
      change.url ?? command.url,
      bearerToken,
    );
    if (typeof bearer !== 'boolean')
      return response('default').json(problem(422, bearer.refused), { status: 422 });
    Object.assign(command, change, { bearerTokenSet: bearer });
    commandsChanged();
    return response(200).json(command);
  }),
  http.delete('/slash-commands/{commandId}', ({ params, response }) => {
    integrations.commands = integrations.commands.filter((c) => c.id !== params.commandId);
    commandsChanged();
    return response(204).empty();
  }),
  http.post('/slash-commands/{commandId}/secret', ({ params, response }) => {
    const command = findCommand(params.commandId);
    if (!command) return response('default').json(problem(404), { status: 404 });
    return response(200).json({ command, secret: secret() });
  }),
  http.get('/slash-commands/{commandId}/deliveries', ({ params, request, response }) =>
    response(200).json(
      deliveryPage(
        integrations.commandDeliveries.get(params.commandId) ?? [],
        new URL(request.url).searchParams,
      ),
    ),
  ),
];

export const commandHandlers = [
  http.get('/channels/{channelId}/commands', ({ params, response }) =>
    response(200).json({ items: commandsIn(params.channelId) }),
  ),
  runHandler,
  ...slashCommandHandlers,
];
