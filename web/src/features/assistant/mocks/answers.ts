// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { assistantAccounts } from './assistants';
import { mockAccounts } from '../../identity/mocks/identity';
import { addMessage, me, stamp, state } from '../../chat/mocks/chatState';
import { holdForReview, mockPersonal } from './answerPreviews';
import {
  endWaiting,
  markedCall,
  mockTrusted,
  questionCall,
  trustedStep,
  type WaitCall,
  waitForConfirmation,
} from './hooks';
import { http } from '../../../mocks/http';
import { alertMe, notifyMe } from '../../notify/mocks/notifyState';
import { mockHint, mockRealtime } from '../../../mocks/realtime';
import { problem } from '../../../mocks/problem';

type Message = components['schemas']['Message'];
type Answer = NonNullable<Message['answer']>;
type NotAsked = components['schemas']['NotAskedAssistant'];

// Assistants answering mentions, as the server's fake model does: a
// message that mentions an assistant member (`<@id>`) opens its queued
// reply in the thread, which then thinks, streams its text word by word
// with "answer.updated" events and closes; the assistants it names but
// does not ask (not a member, disabled, over the limit) are returned for
// the author. "[fake:fail]" makes the call fail, "[fake:call-react]" waits for the caller to confirm
// a reaction (mocks/hooks.ts), "[fake:read-drive]" reads the caller's Drive and waits for their review
// (mocks/answerPreviews.ts). Closing it tells
// the caller who asked, as notify does: a done answer as a reply in the
// thread, a failed one as news of an assistant.

/** In a mention, makes the mock assistant call the tool react on it and
 * wait for the caller to confirm, as an organization'''s confirm hook does. */
export const mockReact = '[fake:call-react]';
/** Makes the mock assistant work longer: steps, a question that waits
 * for the caller (ask_person), then its answer. */
export const mockLongWork = '[fake:long-work]';
export { mockBrowse, mockCommand, mockMail, mockPage, mockTrusted } from './hooks';
const mockReactText = 'I will react to your message.';

/** The answer of the mock model. */
export const mockAnswer =
  'Happy to help. Here is what I read in this thread:\n\n- the question is clear\n- the next step is **yours**\n\nAsk me again if something is missing.';

const token = /<@([0-9a-f-]{36})>/g;
const maxAssistants = 3;
let pace = 150;
let parts = Infinity;

/** Sets the milliseconds between the steps of an answer, and in how many
 * parts its text streams (word by word unless given). Tests use 0 ms and
 * two parts: each part refetches the answer, and thirty of them made a
 * test slow on a busy machine. */
export function setMockAnswerPace(ms: number, inParts = Infinity) {
  pace = ms;
  parts = inParts;
}

// The answers held before they close, and how each goes on (undefined:
// none held), and the next step of each answer still running.
let held: (() => void)[] | undefined;
const running = new Set<ReturnType<typeof setTimeout>>();

/** Holds every answer before it closes, still writing, until
 * releaseMockAnswers: a browser test sees an answer stream however slow
 * the machine is (window.mockHoldAnswers). */
export function holdMockAnswers() {
  held ??= [];
}

/** Stops the answers still running and starts over: an answer a test left
 * streaming does not go on into the next test's fresh mocks. */
export function resetAnswerMock() {
  for (const step of running) clearTimeout(step);
  running.clear();
  held = undefined;
  askedOnce.clear();
}

/** Lets the held answers close and the next ones run through. */
export function releaseMockAnswers() {
  const goOn = held ?? [];
  held = undefined;
  for (const next of goOn) next();
}

/** The milliseconds between the steps of an answer. */
export function answerPace() {
  return pace;
}

/** Opens and streams the answers a new message asks for, and returns the
 * assistants it names but did not ask, as postMessage does. In a direct
 * conversation of the caller with one assistant every message asks it,
 * named or not, and it answers in the conversation; in any other direct
 * conversation a mention asks an assistant that is no member, which
 * answers without joining (docs/explanation/assistants.md#who-pays). The mock's caller is an admin, who
 * sees every assistant, so a non-member is addable where members may be
 * added at all. */
export function answerMentions(m: Message): NotAsked[] {
  if (m.authorKind === 'assistant' || m.markdown === '') return [];
  const assistants = assistantAccounts();
  const direct = directAssistant(m.channelId);
  const ids = [...m.markdown.matchAll(token)].map((match) => match[1] ?? '');
  const named = [...new Set([...(direct ? [direct] : []), ...ids])]
    .map((id) => assistants.find((a) => a.id === id))
    .filter((a) => a !== undefined);
  const asked: string[] = [];
  const notAsked: NotAsked[] = [];
  for (const a of named) {
    const reason = whyNotAsked(m.channelId, a, asked.length);
    if (reason === undefined) asked.push(a.id);
    else
      notAsked.push({
        assistantId: a.id,
        reason,
        addable: reason === 'notMember' && addableIn(m.channelId),
      });
  }
  for (const id of asked) openAnswer(m, id);
  return notAsked;
}

/** The assistant of a direct conversation of the caller and one assistant. */
function directAssistant(channelId: string): string | undefined {
  const members = state.channels.find((c) => c.id === channelId)?.directMembers ?? [];
  const other = members.find((id) => id !== me());
  return members.length === 2 && assistantAccounts().some((a) => a.id === other)
    ? other
    : undefined;
}

/** askAssistant: the reply of an assistant the message names, or of its
 * direct conversation, that is now an enabled member, or undefined (409). */
export function askAgain(m: Message, assistantId: string): Message | undefined {
  const a = assistantAccounts().find((x) => x.id === assistantId);
  const named =
    m.markdown.includes(`<@${assistantId}>`) || directAssistant(m.channelId) === assistantId;
  if (!a || !named) return undefined;
  if (askedOnce.has(`${m.id}:${assistantId}`)) return undefined;
  return whyNotAsked(m.channelId, a, 0) === undefined ? openAnswer(m, assistantId) : undefined;
}

function whyNotAsked(channelId: string, a: { id: string; disabled: boolean }, asked: number) {
  if (state.channels.find((c) => c.id === channelId)?.assistantMode === 'off')
    return 'off' as const;
  if (a.disabled) return 'disabled' as const;
  const direct = state.channels.find((c) => c.id === channelId)?.kind === 'direct';
  if (!direct && !state.members.get(channelId)?.has(a.id)) return 'notMember' as const;
  if (asked === maxAssistants) return 'limit' as const;
  return undefined;
}

function addableIn(channelId: string) {
  const c = state.channels.find((x) => x.id === channelId);
  return c !== undefined && c.kind !== 'direct' && !c.archived;
}

// Which message asked which assistant ("message:assistant"): a message asks
// each assistant once, as the server's unique key holds.
const askedOnce = new Set<string>();

/** Opens the assistant's queued reply to m and streams it, for a mention,
 * a direct conversation and askAssistant. */
function openAnswer(m: Message, assistantId: string): Message {
  askedOnce.add(`${m.id}:${assistantId}`);
  // A direct conversation is answered where the person wrote, a mention in
  // the message's thread.
  const direct = directAssistant(m.channelId);
  const root = direct === assistantId ? m.threadRootId : (m.threadRootId ?? m.id);
  const reply = addMessage(
    m.channelId,
    assistantId,
    '',
    root === undefined ? {} : { threadRootId: root },
  );
  reply.answer = { state: 'queued', forId: m.authorId, steps: [] };
  // As the server: one that is no member says what its call read there.
  const asMember = state.members.get(m.channelId)?.has(assistantId) || direct === assistantId;
  if (!asMember) reply.readGrant = { grant: 'conversation', documents: false };
  emit('message.posted', reply);
  stream(reply, phases(m.markdown), m);
  return reply;
}

/** One phase of an answer: its text so far, its state and the steps it
 * adds, and the call it waits for when it waits. */
type Phase = {
  text: string;
  answer: Pick<Answer, 'state' | 'waitingFor' | 'problem'>;
  steps?: Answer['steps'];
  call?: WaitCall;
};

const step = (s: Omit<Answer['steps'][number], 'at'>) => ({ at: new Date().toISOString(), ...s });

/** The phases an answer goes through. */
function phases(question: string): Phase[] {
  const thinking: Phase = { text: '', answer: { state: 'writing' } };
  if (question.includes('[fake:fail]'))
    return [thinking, { text: '', answer: { state: 'failed', problem: 'unavailable' } }];
  if (question.includes(mockTrusted))
    return [{ ...thinking, steps: [step(trustedStep())] }, ...answering('')];
  if (question.includes(mockPersonal))
    return [{ ...thinking, steps: [step({ tool: 'drive_search' })] }, ...review];
  if (question.includes(mockLongWork))
    return [
      { ...thinking, steps: [step({ text: 'Reading the report' })] },
      {
        text: '',
        answer: { state: 'waiting', waitingFor: 'confirmation' },
        steps: [step({ tool: 'ask_person' })],
        call: questionCall,
      },
      {
        ...thinking,
        steps: [step({ tool: 'run_skill_script' }), step({ text: 'Converting the report' })],
      },
      ...answering(''),
    ];
  const call = markedCall(question);
  if (question.includes(mockReact) || call) {
    const asked: Phase = {
      text: mockReactText,
      answer: { state: 'waiting', waitingFor: 'confirmation' },
      ...(call ? { call } : {}),
    };
    return [thinking, asked, ...answering(mockReactText + '\n\n')];
  }
  return [thinking, ...answering('')];
}

/** A run that read the caller's own data in a shared place: no text, it
 * waits for their review. */
const review: Phase[] = [{ text: '', answer: { state: 'waiting', waitingFor: 'review' } }];

/** The answer streaming after what it said before, then done. */
function answering(before: string): Phase[] {
  const words = mockAnswer.split(/(?<= )/);
  const per = Math.max(1, Math.ceil(words.length / parts));
  const cuts = words.map((_, i) => i + 1).filter((n) => n % per === 0 || n === words.length);
  return [
    ...cuts.map((n): Phase => ({
      text: before + words.slice(0, n).join(''),
      answer: { state: 'writing' },
    })),
    { text: before + mockAnswer, answer: { state: 'done' } },
  ];
}

const closed = (a: { state: Answer['state'] } | undefined) =>
  a?.state === 'done' || a?.state === 'failed';

function stream(reply: Message, rest: Phase[], asked: Message) {
  const [next, ...later] = rest;
  if (!next) return;
  if (held && closed(next.answer)) {
    held.push(() => {
      stream(reply, rest, asked);
    });
    return;
  }
  const step = setTimeout(() => {
    running.delete(step);
    // Deleted, canceled or taken over meanwhile: the run stops.
    if (reply.deleted || closed(reply.answer)) return;
    reply.markdown = next.text;
    reply.answer = {
      ...next.answer,
      forId: asked.authorId,
      steps: [...(reply.answer?.steps ?? []), ...(next.steps ?? [])].slice(-50),
      ...(closed(next.answer) ? { closedAt: stamp() } : {}),
    };
    if (next.text !== '')
      state.versions.set(reply.id, [
        { version: 1, markdown: next.text, createdAt: reply.createdAt },
      ]);
    emit('answer.updated', reply);
    if (next.answer.waitingFor === 'review') {
      holdForReview(reply);
      return;
    }
    if (next.answer.state === 'waiting') {
      waitForConfirmation(reply, asked, next.call, () => {
        stream(reply, later, asked);
      });
      return;
    }
    if (later.length === 0 && asked.authorId === me())
      answered(reply, next.answer.state === 'failed');
    stream(reply, later, asked);
  }, pace);
  running.add(step);
}

/** cancelAssistantAnswer and takeOverAssistantAnswer: the caller is an
 * admin in the mock, who stops any open answer outside a direct
 * conversation, and the person it is for anywhere. */
export const answerStopHandlers = [
  http.post('/assistant-answers/{answerId}/cancel', ({ params, response }) => {
    const status = stop(params.answerId, 'canceled');
    return typeof status === 'number'
      ? response('default').json(problem(status), { status })
      : response(204).empty();
  }),
  http.post('/assistant-answers/{answerId}/take-over', ({ params, response }) => {
    const m = stop(params.answerId, 'takenOver');
    if (typeof m === 'number') return response('default').json(problem(m), { status: m });
    return response(200).json({
      answerId: m.id,
      assistantId: m.authorId,
      channelId: m.channelId,
      ...(m.threadRootId ? { threadRootId: m.threadRootId } : {}),
      markdown: m.markdown,
      steps: m.answer?.steps ?? [],
      files: m.attachments.map((f) => ({
        id: f.id,
        name: f.name,
        contentType: f.contentType,
        size: f.size,
      })),
    });
  }),
];

function stop(answerId: string, how: 'canceled' | 'takenOver'): Message | 403 | 404 | 409 {
  const m = state.messages.find((x) => x.id === answerId);
  if (!m?.answer || m.deleted) return 404;
  const c = state.channels.find((x) => x.id === m.channelId);
  if (m.answer.forId !== me() && c?.kind === 'direct') return 403;
  if (closed(m.answer)) return 409;
  m.answer = {
    ...m.answer,
    state: 'failed',
    problem: how,
    stoppedBy: me(),
    closedAt: stamp(),
  };
  delete m.answer.waitingFor;
  delete m.answer.place;
  endWaiting(m.id);
  emit('answer.updated', m);
  return m;
}

/** What a closed answer tells the caller who asked: a failed one is
 * news of an assistant, kept; a done one alerts as a thread reply or, in
 * a direct conversation itself, as a direct message. */
function answered(reply: Message, failed: boolean) {
  const where = {
    channelId: reply.channelId,
    messageId: reply.id,
    ...(reply.threadRootId ? { threadRootId: reply.threadRootId } : {}),
  };
  if (failed) notifyMe('assistant', { answer: 'failed', actorId: reply.authorId, ...where });
  else alertMe(where);
}

function emit(type: string, m: Message) {
  const thread = m.threadRootId ? { threadRootId: m.threadRootId } : {};
  const event = { type, channelId: m.channelId, messageId: m.id, ...thread };
  mockRealtime.emit(`channel:${m.channelId}`, event, mockHint(type, m));
}

type Channel = components['schemas']['Channel'];

/** updateChannel's `assistant`, as the server checks it: admins only, an
 * observer only in observe mode and then an enabled assistant member, no
 * mode but mention in an encrypted channel. Returns the refusal's status. */
export function setAssistantMode(
  c: Channel,
  set: components['schemas']['ChannelAssistant'],
): 403 | 409 | 422 | undefined {
  if (mockAccounts()[0]?.role !== 'admin') return 403;
  if ((set.mode === 'observe') !== (set.observerId !== undefined)) return 422;
  if (set.mode !== 'mention' && c.encrypted) return 409;
  const observer = assistantAccounts().find((a) => a.id === set.observerId);
  if (set.observerId !== undefined && (!observer || observer.disabled)) return 422;
  if (set.observerId !== undefined && !state.members.get(c.id)?.has(set.observerId)) return 409;
  c.assistantMode = set.mode;
  delete c.observePausedUntil;
  delete c.observePauseReason;
  if (set.observerId === undefined) delete c.observerId;
  else c.observerId = set.observerId;
  return undefined;
}

/** Removing the observer from its channel ends observe mode, as on the server. */
export function dropObserver(channelId: string, userId: string) {
  const c = state.channels.find((x) => x.id === channelId);
  if (c?.observerId !== userId) return;
  c.assistantMode = 'mention';
  delete c.observerId;
  delete c.observePausedUntil;
  delete c.observePauseReason;
}
