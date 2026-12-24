// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { http } from '../../../mocks/http';
import { problem, versionStale } from '../../../mocks/problem';
import { me } from '../../chat/mocks/chatState';
import { state, tools } from './state';

const limits = ['perChannel', 'rows', 'writesPerMinute'] as const;

export const policyHandlers = [
  http.get('/data-set-tools', ({ response }) =>
    response(200).json({
      items: tools.map((x) => ({ ...x, released: state.policy.tools.includes(x.name) })),
    }),
  ),
  http.get('/data-set-policy', ({ response }) => response(200).json(state.policy)),
  http.put('/data-set-policy', async ({ request, response }) => {
    const body = await request.json();
    const { ceilings } = state.policy;
    if (body.version !== state.policy.version)
      return response('default').json(versionStale(), { status: 409 });
    if (limits.some((l) => body.limits[l] < 1 || body.limits[l] > ceilings[l]))
      return response('default').json(problem(422), { status: 422 });
    state.policy = {
      ...state.policy,
      ...body,
      version: body.version + 1,
      updatedBy: me(),
      updatedAt: new Date().toISOString(),
    };
    return response(200).json(state.policy);
  }),
];
