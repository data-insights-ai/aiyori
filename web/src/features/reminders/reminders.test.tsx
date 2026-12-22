// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { api } from '../../api/client';
import { state as chat } from '../chat/mocks/chatState';
import { mockAccounts } from '../identity/mocks/identity';
import { mockSchedulerTick } from '../scheduledmessages/mocks/laterState';
import { mockRealtime } from '../../mocks/realtime';
import { http } from '../../mocks/http';
import { server } from '../../mocks/server';
import { chatPages, chooseMessageAction, general, send, renderChat } from '../chat/testing';
import { LaterLayout, composer, laterPages } from '../scheduledmessages/testing';

const renderLater = (path: string) => {
  renderChat(path, [...chatPages, ...laterPages], LaterLayout);
};

test('/remind me sets a plain reminder instead of posting', async () => {
  renderLater(`/channels/${general}`);
  const box = await composer();
  await send(box, '/remind me to water the plants in 2 hours');
  expect(await screen.findByText(/^Reminder set for/)).toBeInTheDocument();
  const reminders = (await api.GET('/reminders')).data?.items ?? [];
  expect(reminders.map((r) => r.text)).toContain('water the plants');
  await send(box, '/remind me whenever');
  expect(await screen.findByText(/Write it as \/remind me/)).toBeInTheDocument();
});

test('a message can be remembered from its actions, in the Remind submenu', async () => {
  renderLater(`/channels/${general}`);
  const [message] = await screen.findAllByRole('article');
  if (!message) throw new Error('no message');
  await chooseMessageAction(message, 'Remind');
  await userEvent.click(await screen.findByRole('menuitem', { name: 'In 1 hour' }));
  expect(await screen.findByText(/^Reminder set for/)).toBeInTheDocument();
});

test('reminders are done, and one falling due is a notification that alerts', async () => {
  renderLater('/reminders');
  const due = (await screen.findByText('Due', { selector: 'span' })).closest(
    'section',
  ) as HTMLElement;
  await userEvent.click(await within(due).findByRole('button', { name: 'Mark done' }));
  expect(await within(due).findByText('Nothing due')).toBeInTheDocument();
  mockSchedulerTick(new Date(Date.now() + 24 * 60 * 60_000));
  const title = await screen.findByText('Reminder', { selector: 'p' });
  // A notification holds no text: a plain reminder says it is one's own.
  expect(title.parentElement).toHaveTextContent('ReminderYour reminder');
  expect(await within(due).findByText('Prepare the retro')).toBeInTheDocument();
  // Done, its notification is read, so the bell and the inbox let it go.
  const unreadReminders = async () =>
    (
      (await api.GET('/notifications', { params: { query: { unread: true } } })).data?.items ?? []
    ).filter((n) => n.source === 'reminder');
  expect(await unreadReminders()).toHaveLength(1);
  await userEvent.click(await within(due).findByRole('button', { name: 'Mark done' }));
  await waitFor(async () => {
    expect(await unreadReminders()).toHaveLength(0);
  });
});

test('the reminders page reads the messages of a page of reminders in one request; an unreadable one is unavailable', async () => {
  const posted =
    (await api.GET('/channels/{channelId}/messages', { params: { path: { channelId: general } } }))
      .data?.items ?? [];
  for (const m of posted.slice(0, 3)) {
    await api.POST('/reminders', {
      body: { messageId: m.id, remindAt: new Date(Date.now() + 3_600_000).toISOString() },
    });
  }
  // Ada leaves #general, now private: she can no longer read its messages.
  const channel = chat.channels.find((c) => c.id === general);
  if (channel) channel.kind = 'private';
  chat.members.get(general)?.delete(mockAccounts()[0]?.id ?? '');
  const get = vi.spyOn(api, 'GET');
  onTestFinished(() => {
    get.mockRestore();
  });
  renderLater('/reminders');
  expect(await screen.findAllByRole('heading', { name: 'Unavailable message' })).toHaveLength(3);
  expect(screen.getAllByText(/^The message is no longer available\./)).toHaveLength(3);
  // GET's overloads leave its calls untyped.
  const paths = (get.mock.calls as unknown as [string][]).map(([path]) => path);
  // One request per page: one for the due reminders, one for the waiting.
  expect(paths.filter((p) => p === '/messages')).toHaveLength(2);
  expect(paths).not.toContain('/messages/{messageId}');
});

test('assistants set reminders and tasks for the person, who cancels them', async () => {
  renderLater('/reminders');
  expect(await screen.findByText(/set by Release Helper/)).toBeInTheDocument();
  const tasks = (await screen.findByText('Agent tasks', { selector: 'span' })).closest(
    'section',
  ) as HTMLElement;
  expect(await within(tasks).findByText('Summarize #general for me.')).toBeInTheDocument();
  expect(within(tasks).getByText('Recurring task')).toBeInTheDocument();
  expect(within(tasks).getByText('on weekdays')).toBeInTheDocument();
  expect(within(tasks).getByText(/Exporting 60%/)).toBeInTheDocument();
  await userEvent.click(
    within(tasks).getByRole('button', { name: 'Cancel Check whether the migration finished.' }),
  );
  await waitFor(() => {
    expect(
      within(tasks).queryByText('Check whether the migration finished.'),
    ).not.toBeInTheDocument();
  });
});

test('the reminders page follows the conversations of the messages it shows, once for both lists', async () => {
  const about = chat.messages.find((m) => !m.deleted && !m.threadRootId);
  if (!about) throw new Error('the seed has no message');
  const remindAt = new Date(Date.now() + 3_600_000).toISOString();
  await api.POST('/reminders', { body: { messageId: about.id, remindAt } });
  const follows = vi.spyOn(mockRealtime, 'subscribe');
  renderLater('/reminders');
  const topic = `channel:${about.channelId}`;
  await waitFor(() => {
    expect(mockRealtime.topics()).toContain(topic);
  });
  // One subscription for the page, not one per list: together the lists
  // stay within what a connection may subscribe to.
  expect(follows.mock.calls.filter(([followed]) => followed === topic)).toHaveLength(1);
});

test('a reminder opens at its message, a reply in its thread', async () => {
  const reply = chat.messages.find((m) => m.threadRootId && !m.deleted);
  if (!reply?.threadRootId) throw new Error('the seed has no reply');
  const { id, channelId, threadRootId } = reply;
  const remindAt = new Date(Date.now() + 3_600_000).toISOString();
  await api.POST('/reminders', { body: { messageId: id, remindAt } });
  renderLater('/reminders');
  await waitFor(() => {
    const links = screen
      .getAllByRole('link', { name: 'Open message' })
      .map((a) => a.getAttribute('href'));
    expect(links).toContain(`/channels/${channelId}?thread=${threadRootId}&message=${id}`);
  });
});

test('a reminder that could not be marked done or snoozed says so', async () => {
  const broken = { type: 'about:blank', title: 'Internal Server Error', status: 500 };
  server.use(
    http.delete('/reminders/{reminderId}', ({ response }) =>
      response('default').json(broken, { status: 500 }),
    ),
    http.patch('/reminders/{reminderId}', ({ response }) =>
      response('default').json({ ...broken, status: 403 }, { status: 403 }),
    ),
  );
  renderLater('/reminders');
  const [done] = await screen.findAllByRole('button', { name: 'Mark done' });
  if (!done) throw new Error('no reminder');
  await userEvent.click(done);
  expect(await screen.findByText('Something went wrong. Please try again.')).toBeInTheDocument();
  const [snooze] = screen.getAllByRole('button', { name: 'Snooze' });
  if (!snooze) throw new Error('no snooze');
  await userEvent.click(snooze);
  await userEvent.click(await screen.findByRole('menuitem', { name: 'In 1 hour' }));
  expect(await screen.findByText('You are not allowed to do this.')).toBeInTheDocument();
});
