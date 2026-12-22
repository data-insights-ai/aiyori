// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { mockRealtime } from '../../../mocks/realtime';
import { problem, versionStale } from '../../../mocks/problem';
import { mockAllowance, mockWorkspaceRetentionDays } from './policy';

type ChannelLimits = components['schemas']['ChannelWorkflowLimits'];
type Values = components['schemas']['WorkflowChannelLimitValues'];
type Limits = components['schemas']['WorkflowLimits'];

// A channel's own workflow limits in memory, held within the workspace's
// policy as the mock keeps it. The mock's caller manages every channel
// unless a test says otherwise.

const state: {
  own: Map<string, { version: number; limits: Values; retentionDays?: number }>;
  manageable: boolean;
} = { own: new Map(), manageable: true };

/** Starts over with no channel's own limits, managed by the caller. */
export function resetChannelLimitsMock() {
  state.own = new Map();
  state.manageable = true;
}

/** Whether the caller may change a channel's limits (a member may not). */
export function setChannelLimitsManageable(manageable: boolean) {
  state.manageable = manageable;
}

/** Another owner's change of a limit: the next version, and its event. */
export function changeChannelLimitsMock(channelId: string, limits: Values) {
  const own = state.own.get(channelId) ?? { version: 0, limits: {} };
  state.own.set(channelId, {
    ...own,
    version: own.version + 1,
    limits: { ...own.limits, ...limits },
  });
  changed(channelId);
}

function changed(channelId: string) {
  mockRealtime.emit(`channel:${channelId}`, { type: 'workflow.changed', channelId });
}

const names = (l: Limits) => Object.keys(l) as (keyof Limits)[];

function view(channelId: string): ChannelLimits {
  const own = state.own.get(channelId) ?? { version: 0, limits: {} };
  const workspace = mockAllowance().limits;
  const effective = { ...workspace };
  for (const n of names(workspace)) {
    const v = own.limits[n];
    if (v !== undefined)
      effective[n] =
        n === 'minIntervalMinutes' ? Math.max(v, workspace[n]) : Math.min(v, workspace[n]);
  }
  return {
    channelId,
    version: own.version,
    limits: own.limits,
    ...(own.retentionDays !== undefined ? { retentionDays: own.retentionDays } : {}),
    workspace,
    workspaceRetentionDays: mockWorkspaceRetentionDays(),
    effective,
    manageable: state.manageable,
  };
}

function within(body: components['schemas']['ChannelWorkflowLimitsChange']) {
  const workspace = mockAllowance().limits;
  const days = mockWorkspaceRetentionDays();
  const limitsOk = names(workspace).every((n) => {
    const v = body.limits[n];
    if (v === undefined) return true;
    return n === 'minIntervalMinutes' ? v >= workspace[n] : v <= workspace[n];
  });
  return limitsOk && (body.retentionDays === undefined || days === 0 || body.retentionDays <= days);
}

export const channelLimitsHandlers = [
  http.get('/channels/{channelId}/workflow-limits', ({ params, response }) =>
    response(200).json(view(params.channelId)),
  ),
  http.put('/channels/{channelId}/workflow-limits', async ({ params, request, response }) => {
    if (!state.manageable) return response('default').json(problem(403), { status: 403 });
    const body = await request.json();
    const stored = state.own.get(params.channelId)?.version ?? 0;
    if (body.version !== stored) return response('default').json(versionStale(), { status: 409 });
    if (!within(body)) return response('default').json(problem(422), { status: 422 });
    state.own.set(params.channelId, {
      version: stored + 1,
      limits: body.limits,
      ...(body.retentionDays !== undefined ? { retentionDays: body.retentionDays } : {}),
    });
    changed(params.channelId);
    return response(200).json({ ...view(params.channelId), updatedAt: new Date().toISOString() });
  }),
];
