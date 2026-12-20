// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { fireEvent, screen, within } from '@testing-library/react';
import { Link } from '@tanstack/react-router';
import { userEvent } from '@testing-library/user-event';

import { renderPage } from '../../chat/testing';
import { api } from '../../../api/client';
import { allowPersonWorkflowsMock } from '../mocks/policy';
import { Builder } from '../builder';
import { resetWorkflowsMock } from '../mocks/workflowState';
import type { Workflow } from '../queries';
import { OwnWorkflows } from './OwnWorkflows';

// Settings → Workflows on the mocks, signed in as Ada: her own digest,
// and not another person's own.

test('a person lists their own workflows alone and opens one', async () => {
  renderPage(OwnWorkflows);
  const list = await screen.findByRole('region', { name: 'Workflows' });
  expect(await within(list).findByRole('button', { name: /Morning digest/ })).toBeInTheDocument();
  expect(within(list).queryByRole('button', { name: /Their reminder/ })).not.toBeInTheDocument();
  expect(within(list).queryByRole('button', { name: /Daily standup/ })).not.toBeInTheDocument();
  await userEvent.click(within(list).getByRole('button', { name: /Morning digest/ }));
  const dialog = await screen.findByRole('dialog', { name: /Morning digest/ });
  expect(within(dialog).getByText('you (your own workflow)')).toBeInTheDocument();
});

test("a workflow of one's own names the place of each step, and has no label", async () => {
  const w: Workflow = {
    id: crypto.randomUUID(),
    scope: 'person',
    name: 'Mine',
    enabled: true,
    version: 1,
    definition: {
      trigger: { kind: 'member' },
      steps: [{ id: 'sum', kind: 'agent', agentId: '', instruction: 'Hi' }],
    },
    autonomy: 'act',
    manageable: true,
    createdAt: '2026-12-14T09:00:00Z',
    updatedAt: '2026-12-14T09:00:00Z',
  };
  resetWorkflowsMock([w]);
  renderPage(() => (
    <Builder
      channelId={undefined}
      personal
      workflow={w}
      back={<Link to="/" />}
      backLabel="Workflows"
      onSaved={() => undefined}
    />
  ));
  await screen.findByRole('heading', { name: 'Then' });
  expect(screen.queryByRole('combobox', { name: 'Label' })).not.toBeInTheDocument();
  fireEvent.click(screen.getAllByRole('button', { name: /^Step 1:/ })[0] as HTMLElement);
  const place = within(screen.getByRole('region', { name: /^Step 1:/ })).getByRole('combobox', {
    name: 'Channel',
  });
  expect(within(place).queryByRole('option', { name: 'This channel' })).not.toBeInTheDocument();
  expect(
    within(place).queryByRole('option', { name: "The run's channel" }),
  ).not.toBeInTheDocument();
});

test("while the policy turns people's own workflows off, none is created or started", async () => {
  const body = (name: string) => ({
    scope: 'person' as const,
    name,
    definition: { trigger: { kind: 'command' }, steps: [{ id: 'say', kind: 'post', text: 'Hi' }] },
  });
  const started = (await api.POST('/workflows', { body: body('Hello') })).data;
  allowPersonWorkflowsMock(false);
  const made = await api.POST('/workflows', { body: body('Late') });
  expect(made.response.status).toBe(403);
  const run = await api.POST('/workflows/{workflowId}/runs', {
    params: { path: { workflowId: started?.id ?? '' } },
    body: {},
  });
  expect(run.response.status).toBe(403);
});
