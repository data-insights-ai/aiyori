// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { mockRealtime } from '../../../mocks/realtime';

type KillSwitch = components['schemas']['Switch'];

// The kill switches as the server lists them: each module of
// internal/app/features in its order but holds and encryption, which are
// always on, the assistant's parts after it. Every one is on until an
// admin switches it off.

const modules = [
  'drafts',
  'reminders',
  'scheduledmessages',
  'memory',
  'assistant',
  'connectors',
  'emoji',
  'imports',
  'previews',
  'groups',
  'scim',
  'demo',
  'delivery',
  'integrations',
  'gifs',
  'dictation',
  'meetings',
  'google',
  'shares',
  'agents',
  'mcp',
];
const assistantParts = ['runs', 'web-search', 'connectors', 'sandboxes'];

const state = { switches: [] as KillSwitch[] };

/** Starts over with every switch on. */
export function resetSwitchesMock() {
  state.switches = modules.flatMap((name) => [
    { name, on: true, forced: false },
    ...(name === 'assistant'
      ? assistantParts.map((part) => ({
          name: `${name}.${part}`,
          module: name,
          on: true,
          forced: false,
        }))
      : []),
  ]);
}
resetSwitchesMock();

export const switchHandlers = [
  http.get('/workspace/switches', ({ response }) => response(200).json({ items: state.switches })),
  http.put('/workspace/switches/{name}', async ({ params, request, response }) => {
    const entry = state.switches.find((s) => s.name === params.name);
    if (!entry) {
      return response('default').json(
        {
          type: 'about:blank',
          title: 'Not Found',
          status: 404,
          detail: `no such switch: ${params.name}`,
        },
        { status: 404 },
      );
    }
    const { on } = await request.json();
    entry.on = on;
    entry.changedAt = new Date().toISOString();
    mockRealtime.emit('directory', { type: 'switches.changed' });
    return response(200).json(entry);
  }),
];
