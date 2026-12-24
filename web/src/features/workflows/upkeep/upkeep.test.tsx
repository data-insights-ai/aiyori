// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { mockRealtime } from '../../../mocks/realtime';
import {
  channelDetailsPage,
  chatPages,
  engineering,
  general,
  renderChat,
} from '../../chat/testing';
import { mockDocument } from '../../documents/mocks/documents';
import { documentPage, seenBlock } from '../../documents/testing';
import { mockAccounts } from '../../identity/mocks/identity';
import { mockDigest, resetUpkeepMock } from '../mocks/upkeep';
import { state } from '../mocks/workflowState';
import { isRecentParams } from './recentParams';

// #general's upkeep on the mocks, signed in as Ada, and its digest in a
// document.

async function openTab() {
  renderChat(`/channels/${general}/details/workflows`, [...chatPages, channelDetailsPage]);
  return screen.findByRole('region', { name: 'Workflows' });
}

const upkeep = () => state.workflows.find((w) => w.builtIn === 'upkeep');

async function turnOn() {
  await userEvent.click(await screen.findByRole('button', { name: 'Turn on' }));
  const dialog = within(await screen.findByRole('dialog', { name: 'Channel upkeep' }));
  const agents = await dialog.findByRole('combobox', { name: /^Agent/ });
  await waitFor(() => {
    expect(within(agents).getAllByRole('option').length).toBeGreaterThan(1);
  });
  const agent = within(agents).getAllByRole<HTMLOptionElement>('option')[1]?.value ?? '';
  await userEvent.selectOptions(agents, agent);
  return { dialog, agent };
}

test('a manager turns the upkeep on with its agent and when it runs, and it is a workflow of the list', async () => {
  const tab = await openTab();
  const { dialog, agent } = await turnOn();
  const quiet = dialog.getByRole('spinbutton', { name: /Minutes without a message/ });
  expect(quiet).toHaveValue(10);
  await userEvent.clear(quiet);
  await userEvent.type(quiet, '200');
  // The latest is not before the quiet ends.
  expect(dialog.getByText('At least the minutes without a message.')).toBeInTheDocument();
  await userEvent.clear(quiet);
  await userEvent.type(quiet, '30');
  await userEvent.click(dialog.getByRole('button', { name: 'Turn on' }));
  await userEvent.click(await within(tab).findByRole('button', { name: /Channel upkeep/ }));
  expect(upkeep()?.definition.trigger).toMatchObject({ quietMinutes: 30, minMessages: 5 });
  expect(upkeep()?.definition.steps[0]?.agentId).toBe(agent);
  // Its record turns it off, and offers no builder and no autonomy.
  const record = within(await screen.findByRole('dialog', { name: /Channel upkeep/ }));
  expect(record.getByRole('button', { name: 'Turn off' })).toBeInTheDocument();
  expect(record.queryByRole('button', { name: 'Edit' })).not.toBeInTheDocument();
  expect(record.queryByRole('radiogroup')).not.toBeInTheDocument();
});

test('the upkeep there is changes in the same dialog', async () => {
  await openTab();
  const first = await turnOn();
  await userEvent.click(first.dialog.getByRole('button', { name: 'Turn on' }));
  await userEvent.click(await screen.findByRole('button', { name: 'Change upkeep' }));
  const dialog = within(await screen.findByRole('dialog', { name: 'Channel upkeep' }));
  expect(dialog.getByRole('combobox', { name: /^Agent/ })).toHaveValue(first.agent);
  const least = dialog.getByRole('spinbutton', { name: /New messages at least/ });
  await userEvent.clear(least);
  await userEvent.type(least, '2');
  await userEvent.click(dialog.getByRole('button', { name: 'Save' }));
  await waitFor(() => {
    expect(upkeep()?.definition.trigger.minMessages).toBe(2);
  });
  expect(upkeep()?.version).toBe(2);
});

async function openDocument(channelId: string) {
  const document = mockDocument(general, 'Plan', mockAccounts()[1]?.id ?? '', {
    type: 'doc',
    content: [
      { type: 'liveBlock', attrs: { kind: 'recent', params: { channelId } } },
      { type: 'paragraph' },
    ],
  });
  renderChat(`/channels/${general}/documents/${document.id}`, [documentPage]);
  return seenBlock('Recent in this channel');
}

test('a block shows the digest of a channel as its agent wrote it, and follows its runs', async () => {
  const block = await openDocument(engineering);
  expect(await block.findByText(/The channel has no upkeep/)).toBeInTheDocument();
  const now = new Date().toISOString();
  state.workflows.push({
    id: crypto.randomUUID(),
    scope: 'channel',
    channelId: engineering,
    name: 'Channel upkeep',
    builtIn: 'upkeep',
    enabled: true,
    version: 1,
    definition: {
      trigger: { kind: 'quiet' },
      steps: [{ id: 'upkeep', kind: 'agent', agentId: crypto.randomUUID() }],
    },
    autonomy: 'act',
    manageable: true,
    createdAt: now,
    updatedAt: now,
  });
  mockDigest(engineering, 'We ship on **Friday**.');
  // The topic is followed once the data shows.
  await waitFor(() => {
    mockRealtime.emit(`channel:${engineering}`, {
      type: 'workflow_run.changed',
      channelId: engineering,
      workflowId: crypto.randomUUID(),
    });
    expect(block.getByText('Friday')).toBeInTheDocument();
  });
  expect(block.getByText(/^Written by agent .*Nobody checked it\.$/)).toBeInTheDocument();
  // A message it was written from is edited, which takes the digest.
  resetUpkeepMock();
  mockRealtime.emit(`channel:${engineering}`, {
    type: 'message.edited',
    channelId: engineering,
    messageId: crypto.randomUUID(),
  });
  expect(await block.findByText(/No digest yet/)).toBeInTheDocument();
});

test('a reader who may not read the channel sees only that', async () => {
  const block = await openDocument(crypto.randomUUID());
  expect(await block.findByText('You cannot read this channel.')).toBeInTheDocument();
});

test('the insert menu adds the digest of the document’s channel', async () => {
  const document = mockDocument(general, 'Plan', mockAccounts()[1]?.id ?? '');
  renderChat(`/channels/${general}/documents/${document.id}`, [documentPage]);
  await userEvent.click(await screen.findByRole('button', { name: 'Insert live data' }));
  await userEvent.click(await screen.findByRole('menuitem', { name: 'Recent in this channel' }));
  const dialog = within(await screen.findByRole('dialog', { name: 'Show what happened lately' }));
  await userEvent.click(dialog.getByRole('button', { name: 'Show' }));
  const block = await seenBlock('Recent in this channel');
  expect(await block.findByText(/The channel has no upkeep/)).toBeInTheDocument();
});

test('a block takes the parameters of the server’s schema alone', () => {
  expect(isRecentParams({ channelId: engineering })).toBe(true);
  expect(isRecentParams({ channelId: 'engineering' })).toBe(false);
  expect(isRecentParams({ channelId: engineering, days: 3 })).toBe(false);
});
