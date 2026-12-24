// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import { state as chat } from '../../chat/mocks/chatState';
import { changed, current, keepVersion, ownedByCaller, state } from './workflowState';

type Workflow = components['schemas']['Workflow'];

// A channel's upkeep in memory: the built-in workflow among the channel's
// workflows, and the digest a run wrote, which a test gives.

const digests = new Map<string, { text: string; writtenAt: string }>();

export function resetUpkeepMock() {
  digests.clear();
}

/** What a run of the channel's upkeep wrote. */
export function mockDigest(channelId: string, text: string, writtenAt = new Date().toISOString()) {
  digests.set(channelId, { text, writtenAt });
}

const upkeepOf = (channelId: string) =>
  current().workflows.find((w) => w.builtIn === 'upkeep' && w.channelId === channelId);

export const upkeepHandlers = [
  http.put('/channels/{channelId}/upkeep', async ({ params, request, response }) => {
    if (!state.manageable) return response('default').json(problem(403), { status: 403 });
    const { agentId, ...when } = await request.json();
    const now = new Date().toISOString();
    const before = upkeepOf(params.channelId);
    const next: Workflow = {
      ...(before ?? { id: crypto.randomUUID(), createdAt: now }),
      scope: 'channel',
      channelId: params.channelId,
      name: 'Channel upkeep',
      builtIn: 'upkeep',
      ...ownedByCaller(),
      enabled: true,
      version: (before?.version ?? 0) + 1,
      definition: {
        trigger: { kind: 'quiet', ...when },
        steps: [{ id: 'upkeep', kind: 'agent', agentId, instruction: 'Summarize the channel.' }],
      },
      autonomy: 'act',
      manageable: true,
      updatedAt: now,
    };
    delete next.pausedReason;
    const { workflows } = current();
    if (before) {
      keepVersion(before);
      workflows[workflows.indexOf(before)] = next;
    } else workflows.push(next);
    changed(next);
    return response(200).json(next);
  }),
  http.get('/channels/{channelId}/digest', ({ params, response }) => {
    if (!chat.channels.some((c) => c.id === params.channelId))
      return response('default').json(problem(404), { status: 404 });
    const agent = upkeepOf(params.channelId)?.definition.steps[0]?.agentId;
    return response(200).json({
      channelId: params.channelId,
      ...(typeof agent === 'string' ? { agentId: agent, ...digests.get(params.channelId) } : {}),
    });
  }),
];
