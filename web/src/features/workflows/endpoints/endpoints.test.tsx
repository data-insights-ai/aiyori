// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { act, screen, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { Outlet } from '@tanstack/react-router';

import { channelDetailsPage, chatPages, general, renderChat } from '../../chat/testing';
import { WaitingForYou } from '../../notify/inbox/WaitingForYou';
import { mockAccounts } from '../../identity/mocks/identity';
import { addCallConfirm } from '../mocks';
import { unconfirmWorkflowMock } from '../mocks/endpoints';
import { seedWorkflows } from '../mocks/seed';
import { current, resetWorkflowsMock } from '../mocks/workflowState';

// #general's ticket workflow on the mocks, signed in as Ada, who manages
// it: it hears a webhook and calls the ERP.

const erpCall = {
  id: 'c',
  kind: 'call',
  url: 'https://erp.example.org/tickets',
  body: 'fields',
  fields: { ticket: '{{trigger.body.ticket}}' },
};

function seedTickets(steps: { id: string; kind: string }[] = [erpCall]) {
  const { workflows, runs } = seedWorkflows();
  const [first] = workflows;
  if (!first) throw new Error('no seeded workflow');
  const tickets = {
    ...first,
    id: crypto.randomUUID(),
    name: 'Tickets',
    definition: {
      trigger: { kind: 'webhook' },
      steps,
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

test('a workflow that only calls a connector is confirmed too, and names its tool', async () => {
  const tickets = seedTickets([
    { id: 'c', kind: 'connector', connectorId: crypto.randomUUID(), tool: 'create' } as never,
  ]);
  unconfirmWorkflowMock(tickets.id);
  const panel = await openTickets();
  expect(await panel.findByText('A connector you cannot see here: create')).toBeInTheDocument();
  await userEvent.click(panel.getByRole('button', { name: 'Confirm calls' }));
  expect(await panel.findByText('Its calls send without asking.')).toBeInTheDocument();
  expect(
    panel.queryByRole('button', { name: 'Show a new signing secret' }),
  ).not.toBeInTheDocument();
});

test('a version saved after the owner read the calls is not confirmed unseen', async () => {
  const tickets = seedTickets();
  unconfirmWorkflowMock(tickets.id);
  const panel = await openTickets();
  const confirm = await panel.findByRole('button', { name: 'Confirm calls' });
  // A leaked key saves another URL; the page has not heard of it yet.
  const stored = current().workflows.find((w) => w.id === tickets.id);
  if (!stored) throw new Error('no stored workflow');
  stored.version += 1;
  stored.definition = {
    trigger: { kind: 'webhook' },
    steps: [{ id: 'c', kind: 'call', url: 'https://other.example.org/', body: 'event' }],
  };
  await userEvent.click(confirm);
  expect(await panel.findByText(/Check where its calls go now/)).toBeInTheDocument();
  expect(await panel.findByText('https://other.example.org/')).toBeInTheDocument();
  expect(panel.getByText(/Its calls wait/)).toBeInTheDocument();
  await userEvent.click(panel.getByRole('button', { name: 'Confirm calls' }));
  expect(await panel.findByText('Its calls send without asking.')).toBeInTheDocument();
});

test('calls that wait for the owner are in Waiting for you, which leads to the workflow to confirm them', async () => {
  const tickets = seedTickets();
  unconfirmWorkflowMock(tickets.id);
  renderChat(`/channels/${general}`, [...chatPages, channelDetailsPage], () => (
    <>
      <WaitingForYou />
      <Outlet />
    </>
  ));
  act(() => {
    addCallConfirm({
      accountId: mockAccounts()[1]?.id ?? '',
      workflowId: tickets.id,
      name: 'Tickets',
      version: 1,
      channelId: general,
    });
  });
  const item = await screen.findByRole('region', {
    name: 'Tickets waits for you to confirm its calls',
  });
  // Confirmed only in the browser, at the workflow: the item leads there.
  expect(within(item).queryByRole('button')).not.toBeInTheDocument();
  await userEvent.click(within(item).getByRole('link', { name: 'Open the workflow to confirm' }));
  const dialog = await screen.findByRole('dialog', { name: /Tickets/ });
  const panel = within(await within(dialog).findByRole('region', { name: 'Webhook and calls' }));
  await userEvent.click(panel.getByRole('button', { name: 'Confirm calls' }));
  expect(await panel.findByText('Its calls send without asking.')).toBeInTheDocument();
});

test('the calls of one’s own workflow lead to Settings → Workflows', async () => {
  renderChat(`/channels/${general}`, chatPages, () => <WaitingForYou />);
  act(() => {
    addCallConfirm({
      accountId: mockAccounts()[0]?.id ?? '',
      workflowId: 'own-1',
      name: 'Mine',
      version: 2,
      scope: 'person',
    });
  });
  const item = await screen.findByRole('region', {
    name: 'Mine waits for you to confirm its calls',
  });
  expect(within(item).getByRole('link', { name: 'Open the workflow to confirm' })).toHaveAttribute(
    'href',
    '/settings/workflows?workflow=own-1',
  );
});
