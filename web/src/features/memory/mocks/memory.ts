// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { gone, notifyMe } from '../../notify/mocks/notifyState';
import { mockRealtime } from '../../../mocks/realtime';
import { me, state as chat } from '../../chat/mocks/chatState';
import { mockCommandAssistant, mockReleaseHelper } from '../../assistant/mocks/assistants';
import { problem } from '../../../mocks/problem';
import { integrationAccounts } from '../../integrations/mocks/integrationAccounts';

type Entry = components['schemas']['ChannelEntry'];
type Note = components['schemas']['AssistantNote'];
type Change = components['schemas']['ChannelEntryChange'];

// The memory mock: a channel's record, which assistants propose and people
// confirm, and the signed-in person's notes for their own assistants.

const state = {
  entries: [] as Entry[],
  notes: [] as Note[],
  next: 0,
};

function id(): string {
  state.next += 1;
  return `0193a5d0-0000-7000-b000-${state.next.toString().padStart(12, '0')}`;
}

const member = (channelId: string, userId = me()) =>
  chat.members.get(channelId)?.has(userId) === true;
const recordable = (channelId: string) => {
  const c = chat.channels.find((x) => x.id === channelId);
  return c !== undefined && !c.encrypted && member(channelId);
};
const changed = (e: Entry) => {
  mockRealtime.emit(`channel:${e.channelId}`, {
    type: 'channel-entries.changed',
    channelId: e.channelId,
    entryId: e.id,
  });
};
const notesChanged = (n: Note) => {
  mockRealtime.emit(`user:${me()}`, {
    type: 'assistant-notes.changed',
    assistantId: n.assistantId,
    noteId: n.id,
  });
};
const future = (at: string) => new Date(at).getTime() > Date.now();
const ownNote = (noteId: string) => state.notes.find((n) => n.id === noteId);

// A confirmed action item needs an owner who reads the channel and a date.
function assignable(e: Entry): boolean {
  if (e.kind !== 'actionItem' || e.state !== 'confirmed' || e.closed) return true;
  return e.ownerId !== undefined && member(e.channelId, e.ownerId) && e.dueAt !== undefined;
}

// As the server: the owner hears of an action item that reminds them, and
// its notification is read once it no longer does.
const told = new Map<string, string>();
function tellOwner(before: Entry | undefined, after: Entry | undefined) {
  const reminds = (e?: Entry) =>
    e?.kind === 'actionItem' && e.inEffect && !e.closed && e.ownerId === me();
  const id = before?.id ?? after?.id ?? '';
  const was = told.get(id);
  if (reminds(before) && was !== undefined) {
    gone(was);
    told.delete(id);
  }
  if (after && reminds(after))
    told.set(
      id,
      notifyMe('actionItem', {
        channelId: after.channelId,
        ...(after.messageId ? { messageId: after.messageId } : {}),
      }).id,
    );
}

function apply(e: Entry, change: Change): Entry | undefined {
  const next: Entry = { ...e, ...change, updatedAt: new Date().toISOString() };
  if (change.text !== undefined && (change.text.trim() === '' || change.text.length > 500))
    return undefined;
  if (change.dueAt !== undefined && !future(change.dueAt)) return undefined;
  if (change.closed !== undefined) {
    if (!e.inEffect || e.kind === 'decision') return undefined;
    delete next.closedAt;
    if (change.closed) next.closedAt = new Date().toISOString();
    if (!change.closed && e.kind === 'actionItem' && !future(next.dueAt ?? '')) return undefined;
  }
  return assignable(next) ? next : undefined;
}

function change(entryId: string, edit: Change, confirm: boolean): Entry | 404 | 409 | 422 {
  const at = state.entries.findIndex((x) => x.id === entryId);
  const e = state.entries[at];
  if (!e || !recordable(e.channelId)) return 404;
  if (confirm !== (e.state === 'proposed') || (confirm && edit.closed !== undefined)) return 409;
  const base: Entry = confirm
    ? {
        ...e,
        state: 'confirmed',
        inEffect: true,
        confirmedBy: me(),
        confirmedAt: new Date().toISOString(),
      }
    : e;
  const next = apply(base, edit);
  if (!next) return 422;
  state.entries[at] = next;
  tellOwner(e, next);
  changed(next);
  return next;
}

export const memoryHandlers = [
  http.get('/channels/{channelId}/entries', ({ params, query, response }) => {
    if (!recordable(params.channelId))
      return response('default').json(problem(404), { status: 404 });
    const kind = query.get('kind');
    const wanted = query.get('state');
    const messageId = query.get('messageId');
    const automation = query.get('by') === 'automation';
    // By id as the server orders them: the mock's ids grow with each entry.
    const all = state.entries
      .filter(
        (e) =>
          e.channelId === params.channelId &&
          (kind === null || e.kind === kind) &&
          (wanted === null || e.state === wanted) &&
          (messageId === null || e.messageId === messageId) &&
          (!automation || (e.by !== undefined && e.by.kind !== 'person')),
      )
      .sort((a, b) => a.id.localeCompare(b.id));
    const newest = query.get('order') === 'newest';
    if (newest) all.reverse();
    const cursor = query.get('cursor');
    const rest = cursor ? all.filter((e) => (newest ? e.id < cursor : e.id > cursor)) : all;
    const limit = Number(query.get('limit') ?? 50);
    const items = rest.slice(0, limit);
    const next = rest.length > limit ? items.at(-1)?.id : undefined;
    return response(200).json({ items, ...(next ? { nextCursor: next } : {}) });
  }),
  http.post('/channels/{channelId}/entries', async ({ params, request, response }) => {
    if (!recordable(params.channelId))
      return response('default').json(problem(404), { status: 404 });
    const body = await request.json();
    const now = new Date().toISOString();
    const items: Entry[] = body.entries.map((n) => ({
      ...n,
      id: id(),
      channelId: params.channelId,
      state: 'proposed',
      // A person's proposal waits for a confirmation, as on the server.
      inEffect: false,
      by: { kind: 'person' },
      closed: false,
      proposedBy: me(),
      createdAt: now,
      updatedAt: now,
    }));
    state.entries.push(...items);
    items.forEach(changed);
    return response(201).json({ items });
  }),
  http.post('/channel-entries/{entryId}/confirmation', async ({ params, request, response }) => {
    const out = change(params.entryId, await request.json(), true);
    if (typeof out === 'number') return response('default').json(problem(out), { status: out });
    return response(200).json(out);
  }),
  http.patch('/channel-entries/{entryId}', async ({ params, request, response }) => {
    const out = change(params.entryId, await request.json(), false);
    if (typeof out === 'number') return response('default').json(problem(out), { status: out });
    return response(200).json(out);
  }),
  http.delete('/channel-entries/{entryId}', ({ params, response }) => {
    const e = state.entries.find((x) => x.id === params.entryId);
    if (!e || !recordable(e.channelId))
      return response('default').json(problem(404), { status: 404 });
    state.entries = state.entries.filter((x) => x.id !== e.id);
    tellOwner(e, undefined);
    changed(e);
    return response(204).empty();
  }),
  http.get('/assistants/{assistantId}/notes', ({ params, response }) =>
    response(200).json({ items: state.notes.filter((n) => n.assistantId === params.assistantId) }),
  ),
  http.post('/assistants/{assistantId}/notes', async ({ params, request, response }) => {
    const { text } = await request.json();
    if (text.trim() === '' || text.length > 1000)
      return response('default').json(problem(422), { status: 422 });
    const now = new Date().toISOString();
    const n: Note = {
      id: id(),
      assistantId: params.assistantId,
      text,
      createdAt: now,
      updatedAt: now,
    };
    state.notes.push(n);
    notesChanged(n);
    return response(201).json(n);
  }),
  http.patch('/assistant-notes/{noteId}', async ({ params, request, response }) => {
    const n = ownNote(params.noteId);
    const { text } = await request.json();
    if (!n) return response('default').json(problem(404), { status: 404 });
    if (text.trim() === '' || text.length > 1000)
      return response('default').json(problem(422), { status: 422 });
    Object.assign(n, { text, updatedAt: new Date().toISOString() });
    notesChanged(n);
    return response(200).json(n);
  }),
  http.delete('/assistant-notes/{noteId}', ({ params, response }) => {
    const n = ownNote(params.noteId);
    if (!n) return response('default').json(problem(404), { status: 404 });
    state.notes = state.notes.filter((x) => x.id !== n.id);
    notesChanged(n);
    return response(204).empty();
  }),
];

/** Starts over: in #general, the release helper proposed who writes the
 * release notes, the channel decided on Friday, and the signed-in person
 * owns an action item due tomorrow. */
export function resetMemoryMock() {
  state.next = 0;
  state.notes = [];
  state.entries = [];
  const general = chat.channels.find((c) => c.name === 'general');
  const messages = chat.messages.filter((m) => m.channelId === general?.id);
  const question = messages.find((m) => m.markdown.startsWith('Who writes the release notes'));
  const [first, second] = messages;
  if (!general || !question || !first) return;
  const now = new Date().toISOString();
  const confirmed = { confirmedBy: me(), confirmedAt: now };
  const entry = (fields: Partial<Entry> & Pick<Entry, 'kind' | 'text' | 'messageId'>): Entry => ({
    id: id(),
    channelId: general.id,
    state: 'confirmed',
    inEffect: true,
    by: { kind: 'assistant' },
    closed: false,
    proposedBy: mockReleaseHelper()?.id ?? me(),
    createdAt: now,
    updatedAt: now,
    ...fields,
  });
  const due = new Date(Date.now() + 24 * 3_600_000).toISOString();
  const item = entry({
    kind: 'actionItem',
    text: 'Check the release notes.',
    messageId: (second ?? first).id,
    ownerId: me(),
    dueAt: due,
    ...confirmed,
  });
  state.entries = [
    entry({
      kind: 'question',
      text: 'Who writes the release notes?',
      messageId: question.id,
      state: 'proposed',
      inEffect: false,
    }),
    entry({
      kind: 'decision',
      text: 'The release ships on Friday.',
      messageId: first.id,
      ...confirmed,
    }),
    item,
  ];
  state.entries.push(...automationEntries(now));
  told.clear();
  told.set(
    item.id,
    notifyMe('actionItem', { channelId: general.id, messageId: second?.id ?? first.id }, now).id,
  );
  const assistant = mockCommandAssistant(me());
  if (assistant)
    state.notes = [
      {
        id: id(),
        assistantId: assistant.id,
        text: 'I prefer short answers in bullet points.',
        createdAt: now,
        updatedAt: now,
      },
    ];
}

/** #engineering's entries by automation in a channel that acts (docs/explanation/documents-and-polls.md): the daily standup's decision from the deploy bot's message, in
 * effect and not confirmed, and the release helper's question from
 * Devika's, a proposal from foreign input: its URL only the deploy bot's
 * message and a tool's result carried. */
function automationEntries(now: string): Entry[] {
  const engineering = chat.channels.find((c) => c.name === 'engineering');
  const messages = chat.messages.filter((m) => m.channelId === engineering?.id);
  const deployed = messages.find((m) => m.markdown.startsWith('**Deployed**'));
  const flaky = messages.find((m) => m.markdown.startsWith('The flaky test'));
  const standup = integrationAccounts().find((u) => u.displayName === 'Workflow: Daily standup');
  if (!engineering || !deployed || !flaky || !standup) return [];
  const base = {
    channelId: engineering.id,
    state: 'proposed',
    closed: false,
    createdAt: now,
    updatedAt: now,
  } as const;
  return [
    {
      ...base,
      id: id(),
      kind: 'decision',
      text: 'v0.4 is on staging.',
      messageId: deployed.id,
      inEffect: true,
      by: { kind: 'workflow', runId: crypto.randomUUID() },
      proposedBy: standup.id,
    },
    {
      ...base,
      id: id(),
      kind: 'question',
      text: 'Are the v0.4 release notes final?',
      messageId: flaky.id,
      inEffect: false,
      by: { kind: 'assistant', runId: crypto.randomUUID() },
      proposedBy: mockReleaseHelper()?.id ?? me(),
      requestedBy: me(),
      foreignInput: [
        {
          value: 'https://example.org/releases/v0.4',
          // A message of another channel is named by its kind alone (#71).
          from: [{ kind: 'message', id: deployed.id }, { kind: 'message' }, { kind: 'toolResult' }],
        },
      ],
    },
  ];
}

/** Adds count entries a workflow (or by, such as a closed poll) wrote in
 * effect from a message, newer than every entry so far: a channel with
 * many pages of them. */
export function mockAutomationEntries(
  channelId: string,
  messageId: string,
  count: number,
  by?: Entry['by'],
) {
  const now = new Date().toISOString();
  for (let i = 0; i < count; i++)
    state.entries.push({
      id: id(),
      channelId,
      kind: 'decision',
      state: 'proposed',
      inEffect: true,
      by: by ?? { kind: 'workflow', runId: crypto.randomUUID() },
      text: `Standup note ${String(i + 1)}`,
      messageId,
      closed: false,
      createdAt: now,
      updatedAt: now,
    });
}

/** As the server does for a deleted message: its proposals go, and the
 * confirmed entries stay without the link. */
export function forgetMessage(messageId: string) {
  const linked = state.entries.filter((e) => e.messageId === messageId);
  state.entries = state.entries
    .filter((e) => !(e.messageId === messageId && e.state === 'proposed'))
    .map((e) => {
      if (e.messageId !== messageId) return e;
      const unlinked: Entry = { ...e, updatedAt: new Date().toISOString() };
      delete unlinked.messageId;
      return unlinked;
    });
  linked.forEach(changed);
}
