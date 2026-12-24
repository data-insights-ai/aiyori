// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { api } from '../../../../api/client';
import { state } from '../../mocks/chatState';
import { mockMeAs } from '../../../identity/mocks/identity';
import { mockRealtime } from '../../../../mocks/realtime';
import { channelDetailsPage, chatPages, general, renderChat } from '../../testing';

// A channel's record (V2-9) on the mocks: in #general the release helper
// proposed an open question, the channel decided on Friday, and Ada owns
// an action item.

const pages = [...chatPages, channelDetailsPage];

async function openRecord() {
  renderChat(`/channels/${general}/details`, pages);
  await userEvent.click(await screen.findByRole('link', { name: 'Record' }));
  return {
    proposed: await screen.findByRole('region', { name: 'Proposed' }),
    questions: screen.getByRole('region', { name: 'Open questions' }),
  };
}

/** Opens an entry from its row and returns its record. */
async function openEntry(text: string) {
  await userEvent.click(screen.getByRole('button', { name: new RegExp(`^${text}`) }));
  return screen.findByRole('dialog', { name: text });
}

test('a person accepts a proposed question in its row, and later marks it answered', async () => {
  const { proposed, questions } = await openRecord();
  expect(await within(proposed).findByText(/by agent Release Helper/)).toBeInTheDocument();
  expect(within(questions).getByText('No open questions')).toBeInTheDocument();
  // Accept is the row's one action; the rest wait in the record.
  expect(within(proposed).queryByRole('button', { name: 'Reject' })).not.toBeInTheDocument();
  await userEvent.click(
    within(proposed).getByRole('button', { name: 'Accept: Who writes the release notes?' }),
  );
  expect(await within(questions).findByText('Who writes the release notes?')).toBeInTheDocument();
  expect(within(proposed).getByText('Nothing waits to be accepted')).toBeInTheDocument();
  const record = await openEntry('Who writes the release notes?');
  await userEvent.click(within(record).getByRole('button', { name: 'Mark answered' }));
  expect(await within(questions).findByText(/Answered/)).toBeInTheDocument();
});

test('a guest reads what is in effect, not what waits', async () => {
  renderChat(`/channels/${general}/details`, pages);
  mockMeAs('guest');
  await userEvent.click(await screen.findByRole('link', { name: 'Record' }));
  const decisions = await screen.findByRole('region', { name: 'Decisions' });
  expect(await within(decisions).findByText('The release ships on Friday.')).toBeInTheDocument();
  expect(screen.queryByRole('region', { name: 'Proposed' })).not.toBeInTheDocument();
  expect(screen.queryByText('Who writes the release notes?')).not.toBeInTheDocument();
});

test('a rejected proposal is gone, and a done action item is reopened with a new day', async () => {
  const { proposed } = await openRecord();
  const question = await openEntry('Who writes the release notes?');
  await userEvent.click(within(question).getByRole('button', { name: 'Reject' }));
  expect(await within(proposed).findByText('Nothing waits to be accepted')).toBeInTheDocument();
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  const record = await openEntry('Check the release notes.');
  await userEvent.click(within(record).getByRole('button', { name: 'Mark done' }));
  await userEvent.click(await within(record).findByRole('button', { name: 'Reopen' }));
  const dialog = await screen.findByRole('dialog', { name: 'Reopen action item' });
  expect(within(dialog).getByRole('combobox', { name: 'Owner' })).toHaveDisplayValue('Ada Admin');
  await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }));
  await waitFor(() => {
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });
  const reopened = await openEntry('Check the release notes.');
  expect(within(reopened).getByRole('button', { name: 'Mark done' })).toBeInTheDocument();
});

test('what someone else proposes shows up live', async () => {
  const { proposed } = await openRecord();
  await waitFor(() => {
    expect(mockRealtime.topics()).toContain(`channel:${general}`);
  });
  const message = state.messages.find((m) => m.channelId === general);
  await api.POST('/channels/{channelId}/entries', {
    params: { path: { channelId: general } },
    body: {
      entries: [
        { kind: 'decision', text: 'Notes go out on Thursday.', messageId: message?.id ?? '' },
      ],
    },
  });
  expect(await within(proposed).findByText('Notes go out on Thursday.')).toBeInTheDocument();
});

test('a deleted message takes its proposal and leaves confirmed entries without the link', async () => {
  const { proposed } = await openRecord();
  const decisions = screen.getByRole('region', { name: 'Decisions' });
  const decision = await openEntry('The release ships on Friday.');
  expect(within(decision).getByRole('link', { name: 'Go to message' })).toBeInTheDocument();
  const question = state.messages.find((m) =>
    m.markdown.startsWith('Who writes the release notes'),
  );
  const first = state.messages.find((m) => m.channelId === general);
  for (const m of [question, first])
    await api.DELETE('/messages/{messageId}', { params: { path: { messageId: m?.id ?? '' } } });
  expect(await within(proposed).findByText('Nothing waits to be accepted')).toBeInTheDocument();
  await waitFor(() => {
    expect(within(decision).queryByRole('link', { name: 'Go to message' })).not.toBeInTheDocument();
  });
  expect(within(decisions).getByText('The release ships on Friday.')).toBeInTheDocument();
});
