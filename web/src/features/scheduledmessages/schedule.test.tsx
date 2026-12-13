// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { api } from '../../api/client';
import { state as chat } from '../chat/mocks/chatState';
import { mockAccounts } from '../identity/mocks/identity';
import { mockSchedulerTick } from './mocks/laterState';
import { chatPages, fieldText, general, openAdd, renderChat } from '../chat/testing';
import { LaterLayout, composer, laterPages } from './testing';

const renderLater = (path: string) => {
  renderChat(path, [...chatPages, ...laterPages], LaterLayout);
};

/** Opens Send later's menu in the "+" for a text pasted into a composer. */
async function sendLater(box: HTMLElement, text: string) {
  await userEvent.click(box);
  await userEvent.paste(text);
  await userEvent.click((await openAdd()).getByRole('button', { name: 'Send later…' }));
}

test('send later schedules the text and empties the composer', async () => {
  renderLater(`/channels/${general}`);
  const box = await composer();
  await sendLater(box, 'See you tomorrow');
  await userEvent.click(
    await screen.findByRole('menuitem', { name: 'In 30 minutes', hidden: true }),
  );
  // The time waits as a chip, and Send turns into Schedule.
  expect(await screen.findByText(/^Sends /)).toBeInTheDocument();
  expect(fieldText(box)).toBe('See you tomorrow');
  await userEvent.click(screen.getByRole('button', { name: 'Schedule' }));
  expect(await screen.findByText(/^Scheduled for/)).toBeInTheDocument();
  expect(fieldText(box)).toBe('');
  const scheduled = (await api.GET('/scheduled-messages')).data?.items ?? [];
  expect(scheduled.map((m) => m.markdown)).toContain('See you tomorrow');
});

test('a failed scheduled message says why and can be cancelled', async () => {
  renderLater('/scheduled');
  expect(await screen.findByText(/You can no longer post there\./)).toBeInTheDocument();
  expect(
    screen.getByText(/You may no longer notify everyone in this channel\./),
  ).toBeInTheDocument();
  expect(screen.getAllByText('Not sent')).toHaveLength(2);
  // Its title reads as the message does: a mention by its name, no token.
  expect(
    screen.getByRole('heading', { name: '@channel the office is closed on Friday.' }),
  ).toBeInTheDocument();
  // The card of the lunch message: the nearest ancestor with its own actions.
  let lunch: HTMLElement | null = screen.getByRole('heading', { name: 'Who is in for lunch?' });
  while (lunch && !within(lunch).queryByRole('button', { name: 'Cancel message' }))
    lunch = lunch.parentElement;
  await userEvent.click(
    within(lunch as HTMLElement).getByRole('button', { name: 'Cancel message' }),
  );
  await userEvent.click(
    within(await screen.findByRole('dialog')).getByRole('button', { name: 'Cancel message' }),
  );
  await waitFor(() => {
    expect(screen.queryByText(/You can no longer post there\./)).not.toBeInTheDocument();
  });
});

test('send later at a chosen time', async () => {
  renderLater(`/channels/${general}`);
  const box = await composer();
  await sendLater(box, 'At a time of my choosing');
  await userEvent.click(await screen.findByRole('menuitem', { name: 'Choose a time…' }));
  const dialog = await screen.findByRole('dialog', { name: 'Send later' });
  await userEvent.click(within(dialog).getByRole('button', { name: 'Choose' }));
  await userEvent.click(await screen.findByRole('button', { name: 'Schedule' }));
  expect(await screen.findByText(/^Scheduled for/)).toBeInTheDocument();
  const scheduled = (await api.GET('/scheduled-messages')).data?.items ?? [];
  expect(scheduled.map((m) => m.markdown)).toContain('At a time of my choosing');
  const posted =
    (await api.GET('/channels/{channelId}/messages', { params: { path: { channelId: general } } }))
      .data?.items ?? [];
  expect(posted.map((m) => m.markdown)).not.toContain('At a time of my choosing');
});

test('a reader of an announcement channel schedules nothing there, and a message scheduled before fails as not_poster', async () => {
  const [ada, bob] = mockAccounts();
  const c = chat.channels.find((x) => x.name === 'general');
  if (!ada || !bob || !c) throw new Error('no seed');
  const sendAt = new Date(Date.now() + 60 * 60_000).toISOString();
  const early = await api.POST('/scheduled-messages', {
    body: { channelId: c.id, markdown: 'before it changed', sendAt },
  });
  Object.assign(c, { postingMode: 'announcement', readerReplies: true, createdBy: bob.id });
  ada.role = 'member';
  try {
    const refused = await api.POST('/scheduled-messages', {
      body: { channelId: c.id, markdown: 'after it changed', sendAt },
    });
    expect(refused.response.status).toBe(403);
    mockSchedulerTick(new Date(Date.now() + 2 * 60 * 60_000));
    const got = await api.GET('/scheduled-messages/{scheduledMessageId}', {
      params: { path: { scheduledMessageId: early.data?.id ?? '' } },
    });
    expect(got.data).toMatchObject({ state: 'failed', failure: 'not_poster' });
  } finally {
    ada.role = 'admin';
  }
});
