// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { mockRealtime } from '../../../mocks/realtime';
import { me, state as chat } from '../../chat/mocks/chatState';

type AssistantTask = components['schemas']['AssistantTask'];

// What assistants do later for the signed-in person: a follow-up of the
// release helper, a recurring task and a long job of the research aid
// (Ada's own), and Bob's follow-up of the research aid, withheld from its
// owner. With assistantId the list is that assistant's, as its owner or
// an admin sees it; the mock's caller is an admin.

const releaseHelper = '0193a5d0-0000-7000-8000-0000000000e1';
const researchAid = '0193a5d0-0000-7000-8000-0000000000e2';
const bob = '0193a5d0-0000-7000-8000-000000000002';

const state = { tasks: [] as AssistantTask[] };

const inHours = (h: number) => new Date(Date.now() + h * 3600_000).toISOString();

/** Starts over; the assistants' mocks call it after each test. */
export function resetAssistantTaskMock() {
  const general = chat.channels.find((c) => c.name === 'general');
  const user = me();
  state.tasks = [
    {
      id: '0193a5d0-0000-7000-b000-000000000001',
      kind: 'followUp',
      assistantId: releaseHelper,
      userId: user,
      ...(general ? { channelId: general.id } : {}),
      instruction: 'Check whether the migration finished.',
      runAt: inHours(30),
      canceled: false,
      withheld: false,
      createdAt: inHours(-2),
    },
    {
      id: '0193a5d0-0000-7000-b000-000000000002',
      kind: 'recurring',
      assistantId: researchAid,
      userId: user,
      ...(general ? { channelId: general.id } : {}),
      instruction: 'Summarize #general for me.',
      runAt: inHours(14),
      repeat: 'weekdays',
      timeZone: 'Europe/Vienna',
      canceled: false,
      withheld: false,
      createdAt: inHours(-48),
    },
    {
      id: '0193a5d0-0000-7000-b000-000000000003',
      kind: 'connector',
      assistantId: researchAid,
      userId: user,
      ...(general ? { channelId: general.id } : {}),
      tool: 'drive__export',
      status: 'Exporting 60%',
      canceled: false,
      withheld: false,
      createdAt: inHours(-1),
    },
    {
      id: '0193a5d0-0000-7000-b000-000000000004',
      kind: 'followUp',
      assistantId: researchAid,
      userId: bob,
      runAt: inHours(5),
      canceled: false,
      withheld: true,
      createdAt: inHours(-3),
    },
  ];
}

const changed = (id: string) => {
  mockRealtime.emit(`user:${me()}`, { type: 'assistant-tasks.changed', assistantTaskId: id });
};

export const assistantTaskHandlers = [
  http.post('/assistant-tasks', async ({ request, response }) => {
    const body = await request.json();
    const task: AssistantTask = {
      id: crypto.randomUUID(),
      kind: 'recurring',
      assistantId: body.assistantId,
      userId: me(),
      ...(body.channelId ? { channelId: body.channelId } : {}),
      instruction: body.instruction,
      runAt: body.firstRunAt,
      repeat: body.repeat,
      timeZone: body.timeZone,
      canceled: false,
      withheld: false,
      createdAt: new Date().toISOString(),
    };
    state.tasks.push(task);
    changed(task.id);
    return response(201).json(task);
  }),
  http.get('/assistant-tasks', ({ query, response }) => {
    const assistantId = query.get('assistantId');
    const items = state.tasks.filter((t) =>
      assistantId ? t.assistantId === assistantId : t.userId === me(),
    );
    return response(200).json({ items });
  }),
  http.delete('/assistant-tasks/{assistantTaskId}', ({ params, response }) => {
    const task = state.tasks.find((t) => t.id === params.assistantTaskId);
    if (!task)
      return response('default').json(
        { type: 'about:blank', title: 'Not Found', status: 404 },
        { status: 404 },
      );
    // A long job goes once the work role canceled its MCP task; the mock
    // does both at once.
    state.tasks = state.tasks.filter((t) => t !== task);
    changed(task.id);
    return response(204).empty();
  }),
];

resetAssistantTaskMock();
