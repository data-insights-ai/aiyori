// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { general, renderPage } from '../../chat/testing';
import { researchAgent } from '../../invocations/mocks/agents';
import { resetWorkflowsMock, state } from '../mocks/workflowState';
import type { Workflow } from '../queries';
import { builder } from '../testing';

const stored: Workflow = {
  id: crypto.randomUUID(),
  scope: 'channel',
  channelId: general,
  name: 'Check',
  enabled: true,
  version: 1,
  definition: {
    trigger: { kind: 'member' },
    steps: [{ id: 'check', kind: 'agent', agentId: '', instruction: 'Check it.' }],
  },
  autonomy: 'act',
  manageable: true,
  createdAt: '2026-12-14T09:00:00Z',
  updatedAt: '2026-12-14T09:00:00Z',
};

test('an agent that runs outside is chosen by name, with how long to wait for it', async () => {
  resetWorkflowsMock([stored]);
  renderPage(builder(stored));
  const rows = await screen.findAllByRole('button', { name: /^Step 1:/ });
  await userEvent.click(rows[0] as HTMLElement);
  const card = screen.getByRole('region', { name: /^Step 1:/ });
  await userEvent.selectOptions(
    within(card).getByRole('combobox', { name: 'Agent' }),
    await within(card).findByRole('option', { name: 'Research agent (runs outside)' }),
  );
  const wait = within(card).getByRole('spinbutton', { name: 'Stop waiting after … minutes' });
  expect(wait).toHaveAccessibleDescription(/1440 \(24 hours\) when empty/);
  await userEvent.type(wait, '90');
  await userEvent.click(screen.getByRole('button', { name: 'Save version' }));
  await waitFor(() => {
    expect(state.workflows[0]?.definition.steps[0]).toMatchObject({
      agentId: researchAgent.id,
      deadlineMinutes: 90,
    });
  });
});
