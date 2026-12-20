// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { channelDetailsPage, chatPages, general, renderChat } from '../../chat/testing';
import { unconfirmWorkflowMock } from '../mocks/endpoints';
import { seedWorkflows } from '../mocks/seed';
import { resetWorkflowsMock } from '../mocks/workflowState';

// #general's ticket workflow on the mocks, signed in as Ada, who manages
// it: it hears a webhook and calls the ERP.

function seedTickets() {
  const { workflows, runs } = seedWorkflows();
  const [first] = workflows;
  if (!first) throw new Error('no seeded workflow');
  const tickets = {
    ...first,
    id: crypto.randomUUID(),
    name: 'Tickets',
    definition: {
      trigger: { kind: 'webhook' },
      steps: [
        {
          id: 'c',
          kind: 'call',
          url: 'https://erp.example.org/tickets',
          body: 'fields',
          fields: { ticket: '{{trigger.body.ticket}}' },
        },
      ],
    },
  };
  resetWorkflowsMock([...workflows, tickets], runs);
  return tickets;
}

async function openTickets() {
  renderChat(`/channels/${general}/details/workflows`, [...chatPages, channelDetailsPage]);
  const tab = await screen.findByRole('region', { name: 'Workflows' });
  await userEvent.click(await within(tab).findByRole('button', { name: /Tickets/ }));
  const dialog = await screen.findByRole('dialog', { name: /Tickets/ });
  return within(await within(dialog).findByRole('region', { name: 'Webhook and calls' }));
}

test('a manager makes the webhook URL, shown once, and sets a bearer token', async () => {
  seedTickets();
  const panel = await openTickets();
  expect(panel.getByText(/No URL yet/)).toBeInTheDocument();
  await userEvent.click(panel.getByRole('button', { name: 'Create a new URL' }));
  expect(await panel.findByText('Copy the URL of Tickets now')).toBeInTheDocument();
  expect(document.body).toHaveTextContent(/\/api\/v1\/hooks\/workflows\/\S+\?token=\S+/);
  expect(panel.getByText('https://erp.example.org/tickets')).toBeInTheDocument();
  await userEvent.type(panel.getByLabelText(/^Bearer token \(optional\)/), 'erp-token');
  await userEvent.click(
    panel.getByRole('button', { name: 'Save the token for https://erp.example.org/tickets' }),
  );
  expect(await panel.findByLabelText('Remove the bearer token')).toBeInTheDocument();
});

test('the owner confirms the calls of a version an API key saved', async () => {
  const tickets = seedTickets();
  unconfirmWorkflowMock(tickets.id);
  const panel = await openTickets();
  expect(await panel.findByText(/Its calls wait/)).toBeInTheDocument();
  await userEvent.click(panel.getByRole('button', { name: 'Confirm calls' }));
  expect(await panel.findByText('Its calls send without asking.')).toBeInTheDocument();
  expect(panel.queryByRole('button', { name: 'Confirm calls' })).not.toBeInTheDocument();
});
