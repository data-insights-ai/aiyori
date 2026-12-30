// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { addReaction } from '../../chat/mocks/chatExtraState';
import { id, me, state as chat } from '../../chat/mocks/chatState';
import { http } from '../../../mocks/http';
import { gone, notifyMe } from '../../notify/mocks/notifyState';
import { addProposalSource, type Decided } from '../../notify/mocks/proposals';
import { mockRealtime } from '../../../mocks/realtime';
import { problem } from '../../../mocks/problem';
import { alwaysFits, alwaysRule, mailCall } from './trust';

type Hook = components['schemas']['AgentHook'];
type HookRequest = components['schemas']['AgentHookRequest'];
type Confirmation = components['schemas']['AgentConfirmation'];
type Decision = components['schemas']['AgentConfirmationAcceptance'] & { confirm: boolean };
type Message = components['schemas']['Message'];

// The assistants' rule hooks and the calls that wait for the caller, in
// memory. A mention with "[fake:call-react]" makes the answering mock call the
// tool react on it, which waits for the caller's confirmation (as an
// organization's confirm hook does on the server) and goes on once they
// decide.

const state = {
  hooks: [] as Hook[],
  confirmations: [] as Confirmation[],
  // How each waiting answer goes on, and the notification that says it waits.
  waiting: new Map<string, { goOn: (confirmed: boolean) => void; notificationId: string }>(),
};

/** Starts over without hooks or confirmations. */
export function resetHookMock() {
  state.hooks = [];
  state.confirmations = [];
  state.waiting.clear();
}

function told(proposalId: string) {
  mockRealtime.emit(`user:${me()}`, { type: 'proposals.changed', proposalId });
}

/** A call an answer waits for the caller to confirm or answer. */
export type WaitCall = Pick<Confirmation, 'tool' | 'input' | 'target' | 'ask'>;

/** A browser call that the caller must confirm: a URL and typed text. */
export const browserCall = {
  tool: 'use_browser',
  input: {
    steps: [
      { action: 'navigate', url: 'https://example.com/news' },
      { action: 'type', target: '#q', element: 'Search', text: 'quarterly report' },
    ],
  },
  target: 'browser',
};

/** A command with internet that the caller must confirm, over a file of
 * the conversation. */
export const commandCall = {
  tool: 'run',
  input: {
    command:
      'pip download --dest vendor requests==2.32.3 && python -m zipfile -c vendor.zip vendor',
    internet: true,
    files: ['0193a5d0-0000-7000-8000-0000000000f1'],
  },
  target: 'run/internet',
};

/** A web page its asker did not name, which the caller must confirm. */
export const pageCall = {
  tool: 'web_fetch',
  input: { url: 'https://www.example.org/reports/2026/quarterly-results-with-a-long-address.html' },
  target: 'web/www.example.org',
};

/** A document in another channel, which the caller must confirm. */
const documentCall = (): WaitCall => ({
  tool: 'create_document_in_channel',
  input: {
    channel: `<#${chat.channels.find((c) => c.name === 'general')?.id ?? ''}>`,
    title: 'Release notes',
    markdown: '# Release notes\n\n- Files drop anywhere\n- [The plan](https://example.com/plan)',
  },
  target: 'tools/create_document_in_channel',
});

/** Asks for a document in another channel, which waits for the caller. */
export const mockDocument = '[fake:call-document]';
/** Asks for a browser call that types into a page, which waits for the caller. */
export const mockBrowse = '[fake:call-browser]';
/** Asks for a command with internet, which waits for the caller. */
export const mockCommand = '[fake:call-run]';
/** Asks for a web page the question did not name, which waits for the caller. */
export const mockPage = '[fake:call-web]';
/** Asks for a mail to an address the question did not name, which a check stopped. */
export const mockMail = '[fake:call-mail]';
/** Makes the mock assistant send a mail that the caller's rule lets run
 * without asking: a receipt with the rule shows under the answer. */
export const mockTrusted = '[fake:trusted]';

/** The call a question asks for by its marker, if any. */
export function markedCall(question: string): WaitCall | undefined {
  const calls: [string, WaitCall][] = [
    [mockBrowse, browserCall],
    [mockCommand, commandCall],
    [mockPage, pageCall],
    [mockMail, mailCall],
    [mockDocument, documentCall()],
  ];
  return calls.find(([marker]) => question.includes(marker))?.[1];
}

/** A question the mock assistant asks the caller (ask_person). */
export const questionCall: WaitCall = {
  tool: 'ask_person',
  input: { question: 'Should the report be a PDF or a Word file?' },
  target: 'thread',
};

/** Ends the wait of a stopped answer: its pending call expires and its
 * notification goes. */
export function endWaiting(replyId: string) {
  for (const c of state.confirmations) {
    if (c.replyId !== replyId || c.state !== 'pending') continue;
    c.state = 'expired';
    const waiting = state.waiting.get(c.id);
    state.waiting.delete(c.id);
    if (waiting) gone(waiting.notificationId);
    told(c.id);
  }
}

/** Tells the caller that reply waits for them, as notify does. */
export function notifyWaiting(reply: Message) {
  return notifyMe('assistant', {
    channelId: reply.channelId,
    messageId: reply.id,
    actorId: reply.authorId,
    answer: 'waiting',
    ...(reply.threadRootId ? { threadRootId: reply.threadRootId } : {}),
  });
}

/** Makes reply wait for the caller to confirm call, by default a reaction
 * to asked; goOn continues the answer with the decision. */
export function waitForConfirmation(
  reply: Message,
  asked: Message,
  call: WaitCall | undefined,
  goOn: (confirmed: boolean) => void,
) {
  const now = new Date();
  const c: Confirmation = {
    id: id(),
    agentId: reply.authorId,
    channelId: reply.channelId,
    replyId: reply.id,
    ...(reply.threadRootId ? { threadRootId: reply.threadRootId } : {}),
    ...(call ?? {
      tool: 'react',
      input: { message: asked.id, emoji: '👍' },
      target: `messages/${asked.id}`,
    }),
    // The server names the call by SHA-256 of its tool and input; any
    // 64 hex digits stand in for it here.
    callHash: id().replaceAll('-', '').padEnd(64, '0'),
    state: 'pending',
    readsChannel: false,
    readGranted: false,
    createdAt: now.toISOString(),
    expiresAt: new Date(now.getTime() + 24 * 3600_000).toISOString(),
  };
  state.confirmations.push(c);
  const n = notifyWaiting(reply);
  state.waiting.set(c.id, {
    notificationId: n.id,
    goOn: (confirmed) => {
      if (confirmed && c.tool === 'react') addReaction(asked.id, '👍', reply.authorId);
      goOn(confirmed);
    },
  });
  told(c.id);
}

/** What a trust rule holds besides its tools: its level and guards. */
const trustOf = (body: HookRequest) => ({
  ...(body.level ? { level: body.level } : {}),
  ...(body.guards?.length ? { guards: body.guards } : {}),
});

function hookOf(body: HookRequest): Hook {
  const mutation = body.action === 'redact' || body.action === 'cap';
  return {
    id: id(),
    scope: body.scope,
    ...(body.scope === 'person' ? { ownerId: me() } : {}),
    ...(body.ownerId && body.scope !== 'person' ? { ownerId: body.ownerId } : {}),
    name: body.name.trim(),
    action: body.action,
    type: mutation ? 'mutation' : 'validation',
    phase: mutation ? 'response' : 'request',
    events: ['tools/call'],
    tools: body.tools ?? [],
    targets: body.targets ?? [],
    ...(body.pattern ? { pattern: body.pattern } : {}),
    ...(body.maxChars ? { maxChars: body.maxChars } : {}),
    ...trustOf(body),
    priority: body.priority ?? 0,
    mode: body.mode ?? 'active',
    createdBy: me(),
    createdAt: new Date().toISOString(),
  };
}

function invalid(body: HookRequest) {
  return (
    body.name.trim() === '' ||
    (body.action === 'redact') !== Boolean(body.pattern) ||
    (body.action === 'cap') !== (body.maxChars !== undefined) ||
    (body.action === 'trust') !== (body.level !== undefined) ||
    (body.action === 'trust' &&
      (body.scope !== 'organization' || !body.tools?.length || body.tools.includes('*')))
  );
}

/** Whether d decides c as the server takes it: reading only for a
 * confirmed script that asks to read, always only with a yes at a level
 * the call offers, and a question (ask_person) answered, any other call
 * confirmed. */
function valid(c: Confirmation, d: Decision) {
  const question = c.tool === 'ask_person';
  if (d.readChannel && (!d.confirm || !c.readsChannel)) return false;
  if (d.always && (!d.confirm || !alwaysFits(c, d.always))) return false;
  if (d.answer !== undefined) return d.confirm && question && d.answer.trim() !== '';
  return !(d.confirm && question);
}

export const hookHandlers = [
  http.get('/agent-hooks', ({ query, response }) => {
    const scope = query.get('scope');
    const owner = scope === 'person' ? me() : (query.get('ownerId') ?? undefined);
    const items = state.hooks
      .filter((h) => h.scope === scope && h.ownerId === owner)
      .sort((a, b) => a.priority - b.priority || a.name.localeCompare(b.name));
    return response(200).json({ items });
  }),
  // The mock's caller manages every channel and assistant, as an admin.
  http.get('/agent-hooks/owners', ({ query, response }) => {
    const scope = query.get('scope');
    if (scope !== 'channel' && scope !== 'agent')
      return response('default').json(problem(422), { status: 422 });
    const counts = new Map<string, number>();
    for (const h of state.hooks)
      if (h.scope === scope && h.ownerId) counts.set(h.ownerId, (counts.get(h.ownerId) ?? 0) + 1);
    const items = [...counts]
      .map(([ownerId, hooks]) => ({ ownerId, hooks }))
      .sort((a, b) => b.hooks - a.hooks || a.ownerId.localeCompare(b.ownerId));
    return response(200).json({ items });
  }),
  http.post('/agent-hooks', async ({ request, response }) => {
    const body = await request.json();
    if (invalid(body)) return response('default').json(problem(422), { status: 422 });
    const hook = hookOf(body);
    if (
      state.hooks.some(
        (h) => h.scope === hook.scope && h.ownerId === hook.ownerId && h.name === hook.name,
      )
    )
      return response('default').json(problem(409), { status: 409 });
    state.hooks.push(hook);
    mockRealtime.emit(`user:${me()}`, { type: 'hook.changed' });
    return response(201).json(hook);
  }),
  http.delete('/agent-hooks/{hookId}', ({ params, response }) => {
    if (!state.hooks.some((h) => h.id === params.hookId))
      return response('default').json(problem(404), { status: 404 });
    state.hooks = state.hooks.filter((h) => h.id !== params.hookId);
    mockRealtime.emit(`user:${me()}`, { type: 'hook.changed', hookId: params.hookId });
    return response(204).empty();
  }),
];

/** Decides c as the person did, as the server: the call shown (callHash),
 * a decision that fits it; the run the call holds goes on. */
function decide(c: Confirmation, decision: Decision): Decided {
  if (c.state !== 'pending') return { status: 409 };
  if (decision.confirm && decision.callHash !== c.callHash) return { status: 409 };
  const { confirm, readChannel = false, answer } = decision;
  if (!valid(c, decision)) return { status: 422 };
  c.state = confirm ? 'confirmed' : 'refused';
  c.readGranted = readChannel;
  if (answer !== undefined) c.answer = answer.trim();
  if (decision.always) {
    state.hooks.push(alwaysRule(c, decision.always));
    mockRealtime.emit(`user:${me()}`, { type: 'hook.changed' });
  }
  const waiting = state.waiting.get(c.id);
  state.waiting.delete(c.id);
  if (waiting) {
    gone(waiting.notificationId);
    waiting.goOn(confirm);
  }
  told(c.id);
  return { details: c as unknown as Record<string, unknown> };
}

const pending = (id: string) => state.confirmations.find((c) => c.id === id);

// The calls that wait for the caller, among their proposals.
addProposalSource({
  kinds: ['toolCall'],
  list: () =>
    state.confirmations
      .filter((c) => c.state === 'pending')
      .map((c) => ({
        id: c.id,
        kind: 'toolCall',
        proposedBy: c.agentId,
        channelId: c.channelId,
        messageId: c.replyId,
        createdAt: c.createdAt,
        expiresAt: c.expiresAt,
        decidable: true,
        details: c,
      })),
  accept: (p, edits) => {
    const c = pending(p.id);
    if (!c) return { status: 404 };
    if (typeof edits?.callHash !== 'string') return { status: 422 };
    return decide(c, { ...(edits as Omit<Decision, 'confirm'>), confirm: true });
  },
  reject: (p) => {
    const c = pending(p.id);
    if (!c) return { status: 404 };
    const d = decide(c, { callHash: c.callHash, confirm: false });
    return 'status' in d ? d : undefined;
  },
});

/** Every hook in memory, for the mock of what an assistant can do. */
export const mockHooks = (): Hook[] => state.hooks;

/** The step of a mail the caller's rule for Ann let run, the rule made
 * once. */
export function trustedStep() {
  const rule = state.hooks.find((h) => h.name === 'always: mail:ann@example.com');
  if (rule) return { tool: 'my_mail_send', rule: rule.id, to: 'ann@example.com' };
  const c = { ...mailCall, id: id(), channelId: id() } as unknown as Confirmation;
  const made = { ...alwaysRule(c, { level: 'target', targets: ['mail:ann@example.com'] }) };
  state.hooks.push(made);
  return { tool: 'my_mail_send', rule: made.id, to: 'ann@example.com' };
}
