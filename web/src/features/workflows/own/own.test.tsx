// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { renderPage } from '../../chat/testing';
import { api } from '../../../api/client';
import { allowPersonWorkflowsMock } from '../mocks/policy';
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

test("a new workflow of one's own asks for the place of each step", async () => {
  renderPage(OwnWorkflows);
  await userEvent.click(await screen.findByRole('button', { name: 'New workflow' }));
  const editor = await screen.findByRole('dialog', { name: 'New workflow of your own' });
  expect(within(editor).queryByRole('combobox', { name: /Label/ })).not.toBeInTheDocument();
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
