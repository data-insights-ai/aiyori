// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { api } from '../../../api/client';
import { mockDocument } from '../../documents/mocks/documents';
import { documentPage, seenBlock } from '../../documents/testing';
import { mockAccounts } from '../../identity/mocks/identity';
import { state } from '../mocks/chatState';
import { answerForm } from '../mocks/formState';
import { emitMessageEvent } from '../mocks/reactions';
import { engineering, general, renderChat } from '../testing';
import { isPollParams, messageIn } from './pollParams';

async function postPoll(channelId: string) {
  const posted = await api.POST('/channels/{channelId}/messages', {
    params: { path: { channelId } },
    body: { markdown: 'Where do we meet?', poll: { options: ['Vienna', 'Graz'] } },
  });
  return posted.data?.id ?? '';
}

async function openDocument(...content: object[]) {
  const document = mockDocument(general, 'Plan', mockAccounts()[1]?.id ?? '', {
    type: 'doc',
    content: [...content, { type: 'paragraph' }],
  });
  renderChat(`/channels/${general}/documents/${document.id}`, [documentPage]);
  await screen.findByRole('textbox', { name: 'Text of Plan' });
}

const poll = (messageId: string) => ({
  type: 'liveBlock',
  attrs: { kind: 'poll', params: { messageId } },
});
const shown = () => seenBlock('Poll');

test('a poll in a document takes a vote and shows what others vote elsewhere', async () => {
  const id = await postPoll(engineering);
  await openDocument(poll(id));
  const block = await shown();
  await userEvent.click(await block.findByRole('radio', { name: 'Graz' }));
  await userEvent.click(block.getByRole('button', { name: 'Vote' }));
  await waitFor(() => {
    expect(block.getByRole('status')).toHaveTextContent('You voted for Graz.');
  });
  answerForm(id, {
    userId: mockAccounts()[1]?.id ?? '',
    action: 'vote',
    values: { choice: { selected: ['0'] } },
    answeredAt: new Date().toISOString(),
  });
  emitMessageEvent('interaction.answered', id, mockAccounts()[1]?.id ?? '');
  await waitFor(() => {
    expect(block.getByRole('status')).toHaveTextContent('2 people voted.');
  });
});

test('the insert menu takes the link of a poll and refuses another', async () => {
  const id = await postPoll(general);
  await openDocument();
  await userEvent.click(await screen.findByRole('button', { name: 'Insert live data' }));
  await userEvent.click(await screen.findByRole('menuitem', { name: 'Poll' }));
  const dialog = within(await screen.findByRole('dialog', { name: 'Show a poll' }));
  const link = dialog.getByRole('textbox', { name: 'Link to the poll' });
  const other = state.messages.find((m) => m.channelId === general)?.id ?? '';
  await userEvent.type(link, `https://chat.example.org/messages/${other}`);
  await userEvent.click(dialog.getByRole('button', { name: 'Show' }));
  expect(await dialog.findByText('This is no link to a poll’s message.')).toBeInTheDocument();
  await userEvent.clear(link);
  await userEvent.type(link, `https://chat.example.org/messages/${id}`);
  await userEvent.click(dialog.getByRole('button', { name: 'Show' }));
  const block = await shown();
  expect(await block.findByRole('radio', { name: 'Vienna' })).toBeInTheDocument();
});

test('a poll the reader cannot read says only that', async () => {
  await openDocument(poll(crypto.randomUUID()));
  expect(await (await shown()).findByText(/You cannot read this poll/)).toBeInTheDocument();
});

test('a message is found in its link and in its conversation’s', () => {
  const id = '0193a5d0-0000-7000-9000-000000000007';
  expect(messageIn(`https://c.example.org/messages/${id}`)).toBe(id);
  expect(messageIn(`https://c.example.org/channels/x?thread=y&message=${id}`)).toBe(id);
  expect(messageIn(id)).toBeUndefined();
});

test('a block takes the id of a message and nothing else, as the server does', () => {
  const messageId = '0193a5d0-0000-7000-9000-000000000007';
  expect(isPollParams({ messageId })).toBe(true);
  expect(isPollParams({ messageId: 'x' })).toBe(false);
  expect(isPollParams({ messageId, limit: 1 })).toBe(false);
});
