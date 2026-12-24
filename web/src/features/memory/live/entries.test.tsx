// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { mockRealtime } from '../../../mocks/realtime';
import { engineering, general, renderChat } from '../../chat/testing';
import { mockDocument } from '../../documents/mocks/documents';
import { documentPage, seenBlock } from '../../documents/testing';
import { mockAccounts, mockMeAs } from '../../identity/mocks/identity';
import { state } from '../mocks/memory';
import { isEntriesParams } from './entriesParams';

// #engineering's record on the mocks, shown in documents of #general.

const decision = 'v0.4 is on staging.';
const question = 'Are the v0.4 release notes final?';

async function openDocument(params: object, role: 'admin' | 'guest' = 'admin') {
  const document = mockDocument(general, 'Plan', mockAccounts()[1]?.id ?? '', {
    type: 'doc',
    content: [{ type: 'liveBlock', attrs: { kind: 'entries', params } }, { type: 'paragraph' }],
  });
  renderChat(`/channels/${general}/documents/${document.id}`, [documentPage]);
  mockMeAs(role);
  return seenBlock('Record entries');
}

test('a block shows the entries of its kind and state, and follows another channel’s changes', async () => {
  const block = await openDocument({ channelId: engineering, kind: 'decision' });
  expect(await block.findByText(decision)).toBeInTheDocument();
  expect(block.queryByText(question)).not.toBeInTheDocument();
  const entry = state.entries.find((e) => e.text === decision);
  if (!entry) throw new Error('no entry');
  state.entries = state.entries.map((e) =>
    e.id === entry.id ? { ...e, text: 'v0.4 is on production.' } : e,
  );
  // The topic is followed once the data shows.
  await waitFor(() => {
    mockRealtime.emit(`channel:${engineering}`, {
      type: 'channel-entries.changed',
      channelId: engineering,
      entryId: entry.id,
    });
    expect(block.getByText('v0.4 is on production.')).toBeInTheDocument();
  });
});

test('a block of proposed entries shows what waits, an entry opens beside the text', async () => {
  const block = await openDocument({ channelId: engineering, state: 'proposed' });
  await userEvent.click(
    await block.findByRole('button', { name: new RegExp(`^${question.replace('?', '\\?')}`) }),
  );
  expect(await screen.findByRole('dialog', { name: question })).toBeInTheDocument();
});

test('a guest sees nothing that waits in a block either', async () => {
  const block = await openDocument({ channelId: engineering, state: 'proposed' }, 'guest');
  expect(await block.findByText(decision)).toBeInTheDocument();
  expect(block.queryByText(question)).not.toBeInTheDocument();
});

test('a reader who may not read the channel sees only that', async () => {
  const block = await openDocument({ channelId: crypto.randomUUID() });
  expect(await block.findByText(/You cannot read these entries/)).toBeInTheDocument();
});

test('the insert menu asks which entries, of the document’s channel', async () => {
  const document = mockDocument(general, 'Plan', mockAccounts()[1]?.id ?? '');
  renderChat(`/channels/${general}/documents/${document.id}`, [documentPage]);
  await userEvent.click(await screen.findByRole('button', { name: 'Insert live data' }));
  await userEvent.click(await screen.findByRole('menuitem', { name: 'Record entries' }));
  const dialog = within(await screen.findByRole('dialog', { name: 'Show record entries' }));
  await userEvent.selectOptions(dialog.getByRole('combobox', { name: 'Kind' }), 'Open question');
  await userEvent.click(dialog.getByRole('checkbox', { name: /Leave out/ }));
  await userEvent.click(dialog.getByRole('button', { name: 'Show' }));
  const block = await seenBlock('Record entries');
  expect(await block.findByText('Open questions · In effect · Open')).toBeInTheDocument();
});

test('a block takes the parameters of the server’s schema alone', () => {
  expect(isEntriesParams({ channelId: engineering, kind: 'decision', open: true })).toBe(true);
  expect(isEntriesParams({ channelId: 'engineering' })).toBe(false);
  expect(isEntriesParams({ channelId: engineering, limit: 3 })).toBe(false);
});
