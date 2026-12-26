// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from 'vitest';
import { api } from '../../../api/client';
import { state as chat } from '../../chat/mocks/chatState';
import { touchApplied } from './updates';
import { shipNext } from './written';

const general = chat.channels.find((c) => c.name === 'general')?.id ?? '';

async function standup() {
  const { data } = await api.POST('/applied-agent-templates', {
    body: {
      templateId: 'daily-standup',
      templateVersion: 1,
      values: { channel: general, questions: 'What blocks you?' },
      agent: { owner: 'me', provider: 'anthropic', model: 'claude-sonnet-5-5' },
    },
  });
  if (!data) throw new Error('the standup was not applied');
  const path = { params: { path: { appliedId: data.id } } };
  return { applied: data, path, part: (kind: string) => data.parts.find((p) => p.kind === kind) };
}

const renamed = () => {
  shipNext('daily-standup', (d) => ({
    ...d,
    parts: d.parts.map((p) => (p.kind === 'agent' ? { ...p, displayName: 'Second' } : p)),
  }));
};

test('the mock updates a template as the server does: compared, refused when stale, then written', async () => {
  const { applied, path } = await standup();
  const same = await api.POST('/applied-agent-templates/{appliedId}/update-previews', {
    ...path,
    body: {},
  });
  expect(same.data?.parts.map((p) => p.state)).toEqual(applied.parts.map(() => 'same'));
  renamed();
  const { data } = await api.POST('/applied-agent-templates/{appliedId}/update-previews', {
    ...path,
    body: {},
  });
  expect(data).toMatchObject({ fromVersion: 1, templateVersion: 2, applicable: true });
  const agent = data?.parts.find((p) => p.after.kind === 'agent');
  expect(agent).toMatchObject({ state: 'changed', writes: true });
  expect(agent?.after.agent?.displayName).toBe('Second');
  expect(agent?.now?.name).not.toBe('Second');

  const stale = await api.POST('/applied-agent-templates/{appliedId}/updates', {
    ...path,
    body: { templateVersion: 1 },
  });
  expect(stale.response.status).toBe(409);
  const updated = await api.POST('/applied-agent-templates/{appliedId}/updates', {
    ...path,
    body: { templateVersion: 2 },
  });
  expect(updated.data?.templateVersion).toBe(2);
  expect(updated.data?.parts.map((p) => p.id)).toEqual(applied.parts.map((p) => p.id));
  const read = await api.GET('/applied-agent-templates/{appliedId}', path);
  expect(read.data?.templateVersion).toBe(2);
});

test('an edited, a gone and a hidden part stay unless the request names them', async () => {
  const { path, part } = await standup();
  const [agent, flow] = [part('agent'), part('workflow')];
  if (!agent || !flow) throw new Error('the standup has no agent or workflow');
  renamed();
  touchApplied(agent, 'edited');
  touchApplied(flow, 'gone');
  const states = async (body: { overwrite?: string[]; restore?: string[] }) => {
    const { data } = await api.POST('/applied-agent-templates/{appliedId}/update-previews', {
      ...path,
      body,
    });
    return data?.parts.filter((p) => p.state !== 'same').map((p) => [p.state, p.writes]);
  };
  expect(await states({})).toEqual([
    ['edited', false],
    ['gone', false],
  ]);
  const named = { overwrite: [agent.id], restore: [flow.id] };
  expect(await states(named)).toEqual([
    ['edited', true],
    ['gone', true],
  ]);
  const { data } = await api.POST('/applied-agent-templates/{appliedId}/updates', {
    ...path,
    body: { templateVersion: 2, ...named },
  });
  const made = data?.parts.find((p) => p.kind === 'workflow');
  expect(made?.id).not.toBe(flow.id);
  expect(await states({})).toEqual([]);
  if (made) touchApplied(made, 'hidden');
  expect(await states({ restore: [made?.id ?? ''] })).toEqual([['hidden', false]]);
});
