// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClient } from '@tanstack/react-query';
import { Outlet } from '@tanstack/react-router';
import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { api } from '../../../api/client';
import { forgetAccount } from '../../identity';
import { resetGifMock } from '../../gifs/mocks/gifs';
import { matchOnly } from '../../../test/media';
import { chatPages, engineering, fieldText, general, releaseThread, renderChat } from '../testing';
import { me } from '../mocks/chatState';
import { SignedInTopics } from '../../../realtime/useTopic';
import { setMockAnswerPace } from '../../assistant/mocks/answers';

/** The realtime topics, which carry a draft's revision. */
function WithTopics() {
  return (
    <>
      <SignedInTopics me={me()} />
      <Outlet />
    </>
  );
}

// The composer's pill, on a phone (and at a desk where it says so): "+",
// the text, the picker and the action button, and what "+" adds; on the
// mocks, signed in as Ada.

beforeEach(() => {
  matchOnly('(pointer: coarse), (max-width: 720px)', '(max-width: 720px)');
  resetGifMock({ enabled: true, keySet: true });
});
afterEach(() => {
  resetGifMock();
});

const composer = () => screen.findByRole('textbox', { name: 'Message #general' });
const more = () => screen.getByRole('button', { name: 'Add' });

/** Opens the sheet and returns it. */
async function openSheet() {
  await userEvent.click(more());
  return within(await screen.findByRole('dialog', { name: 'Add' }));
}

/** The sheet closed and the text has the focus back. */
/** Picks Send later's "Tomorrow at 9:00" from the "+", which closes. */
async function sendTomorrow(field: HTMLElement) {
  await userEvent.click((await openSheet()).getByRole('button', { name: 'Send later…' }));
  await userEvent.click(
    await screen.findByRole('menuitem', { name: 'Tomorrow at 9:00', hidden: true }),
  );
  await expectClosed(field);
}

async function expectClosed(field: HTMLElement) {
  await waitFor(() => {
    expect(screen.queryByRole('dialog', { name: 'Add' })).not.toBeInTheDocument();
  });
  await waitFor(() => {
    expect(field).toHaveFocus();
  });
}

test('the pill holds "+", the text, the picker and the action; "+" only adds things', async () => {
  renderChat(`/channels/${general}`);
  await composer();
  for (const name of ['Add', 'Emoji and GIF', 'Send'])
    expect(screen.getByRole('button', { name })).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Attach files' })).not.toBeInTheDocument();
  const sheet = await openSheet();
  expect(
    sheet.getAllByRole('button').map((b) => b.getAttribute('aria-label') ?? b.textContent),
  ).toEqual([
    'Close',
    'Attach files',
    'Poll…',
    'Document…',
    'Send later…',
    'Priority…',
    'Write with agent…',
  ]);
});

test('a reply in a thread has the same pill, without a priority', async () => {
  renderChat(`/channels/${engineering}?thread=${releaseThread}`);
  const thread = within(await screen.findByRole('region', { name: 'Thread' }));
  await thread.findByRole('textbox', { name: 'Message the thread' });
  for (const name of ['Add', 'Emoji and GIF', 'Send'])
    expect(thread.getByRole('button', { name })).toBeInTheDocument();
  await userEvent.click(thread.getByRole('button', { name: 'Add' }));
  const sheet = within(await screen.findByRole('dialog', { name: 'Add' }));
  expect(sheet.queryByRole('button', { name: 'Priority…' })).not.toBeInTheDocument();
});

test('the action button is Send, greyed while the draft is empty and live once it is not', async () => {
  // jsdom has no speech recognition, as Firefox: no microphone (src/features/dictation).
  renderChat(`/channels/${general}`);
  const field = await composer();
  const send = screen.getByRole('button', { name: 'Send' });
  expect(send.className).toContain('primary');
  // Nothing to send: it says so, stays in the tab order, greyed, and does nothing.
  expect(send).toHaveAttribute('aria-disabled', 'true');
  expect(send).toHaveAccessibleDescription('Nothing to send yet.');
  expect(send).toHaveAttribute('type', 'button');
  expect(screen.queryByRole('button', { name: 'Dictate' })).toBeNull();
  await userEvent.type(field, 'Hello');
  // The same button, so it keeps its place and the focus.
  expect(screen.getByRole('button', { name: 'Send' })).toBe(send);
  expect(send).not.toHaveAttribute('aria-disabled');
  await userEvent.type(field, '{Enter}there');
  // Enter adds a line on a phone; Send sends.
  expect(fieldText(field)).toBe('Hello\nthere');
  await userEvent.click(send);
  await waitFor(() => {
    expect(fieldText(field)).toBe('');
  });
  expect(send).toHaveAttribute('aria-disabled', 'true');
});

test('Attach files takes the chosen files and closes the sheet', async () => {
  renderChat(`/channels/${general}`);
  const field = await composer();
  const sheet = await openSheet();
  sheet.getByRole('button', { name: 'Attach files' });
  const input = document.querySelector<HTMLInputElement>('dialog input[type="file"]');
  if (!input) throw new Error('no file input');
  await userEvent.upload(input, new File(['quarterly'], 'report.txt', { type: 'text/plain' }));
  await expectClosed(field);
  const pending = screen.getByRole('list', { name: 'Files for this message' });
  expect(await within(pending).findByText('ready')).toBeInTheDocument();
});

test('a priority shows as a chip and a dot on "+", and × drops it', async () => {
  renderChat(`/channels/${general}`);
  const field = await composer();
  await userEvent.click((await openSheet()).getByRole('button', { name: 'Priority…' }));
  await userEvent.click(await screen.findByRole('menuitemradio', { name: 'Urgent', hidden: true }));
  await expectClosed(field);
  expect(screen.getByText('Urgent')).toBeInTheDocument();
  expect(more().className).toContain('is-marked');
  await userEvent.click(screen.getByRole('button', { name: 'Remove the priority' }));
  expect(screen.queryByText('Urgent')).not.toBeInTheDocument();
  expect(more().className).not.toContain('is-marked');
});

test('a time from "+" waits as a chip, Send becomes Schedule, and × sends now again', async () => {
  renderChat(`/channels/${general}`);
  const field = await composer();
  await userEvent.type(field, 'After lunch');
  await sendTomorrow(field);
  expect(screen.getByText(/^Sends /)).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Send now instead' }));
  expect(screen.queryByText(/^Sends /)).not.toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Send' })).toBeInTheDocument();
});

test('a long press on Send opens Send later, and Schedule schedules the draft', async () => {
  renderChat(`/channels/${general}`);
  const field = await composer();
  await userEvent.type(field, 'After lunch');
  const send = screen.getByRole('button', { name: 'Send' });
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
  try {
    fireEvent.pointerDown(send, { pointerType: 'touch' });
    vi.advanceTimersByTime(600);
  } finally {
    vi.useRealTimers();
  }
  fireEvent.pointerUp(send, { pointerType: 'touch' });
  // The press that opened the menu sends nothing.
  fireEvent.click(send);
  expect(fieldText(field)).toBe('After lunch');
  await userEvent.click(
    await screen.findByRole('menuitem', { name: 'Tomorrow at 9:00', hidden: true }),
  );
  const schedule = await screen.findByRole('button', { name: 'Schedule' });
  expect(schedule).toBe(send);
  await userEvent.click(schedule);
  await waitFor(() => {
    expect(fieldText(field)).toBe('');
  });
  expect(screen.queryByText(/^Sends /)).not.toBeInTheDocument();
  const scheduled = (await api.GET('/scheduled-messages')).data?.items ?? [];
  expect(scheduled.map((m) => m.markdown)).toContain('After lunch');
});

test('at a desk a right-click on Send opens Send later, which schedules the file too', async () => {
  matchOnly();
  renderChat(`/channels/${general}`);
  const field = await composer();
  await userEvent.type(field, 'Report');
  await userEvent.pointer({
    keys: '[MouseRight]',
    target: screen.getByRole('button', { name: 'Send' }),
  });
  await userEvent.click(
    await screen.findByRole('menuitem', { name: 'Tomorrow at 9:00', hidden: true }),
  );
  expect(await screen.findByRole('button', { name: 'Schedule' })).toBeEnabled();
  const add = await openSheet();
  add.getByRole('button', { name: 'Attach files' });
  const input = document.querySelector<HTMLInputElement>('[role="dialog"] input[type="file"]');
  if (!input) throw new Error('no file input');
  await userEvent.upload(input, new File(['quarterly'], 'report.txt', { type: 'text/plain' }));
  expect(await screen.findByText('report.txt')).toBeInTheDocument();
  const schedule = screen.getByRole('button', { name: 'Schedule' });
  await waitFor(() => {
    expect(schedule).toBeEnabled();
  });
  await userEvent.click(schedule);
  await waitFor(() => {
    expect(screen.queryByText('report.txt')).not.toBeInTheDocument();
  });
  const scheduled = (await api.GET('/scheduled-messages')).data?.items ?? [];
  expect(scheduled.find((m) => m.markdown === 'Report')?.attachmentIds).toHaveLength(1);
});

test('the help to write opens from the sheet, and its suggestion goes into the text', async () => {
  setMockAnswerPace(0, 2);
  renderChat(`/channels/${general}`, chatPages, WithTopics);
  const field = await composer();
  await userEvent.type(field, 'i do teh release');
  await userEvent.click((await openSheet()).getByRole('button', { name: 'Write with agent…' }));
  await userEvent.click(await screen.findByRole('button', { name: 'Improve' }));
  await userEvent.click(await screen.findByRole('button', { name: 'Use it' }));
  await waitFor(() => {
    expect(fieldText(field)).toBe('I do the release');
  });
});

test('Schedule says why it is off: files without text', async () => {
  renderChat(`/channels/${general}`);
  const field = await composer();
  await sendTomorrow(field);
  await openSheet();
  const input = document.querySelector<HTMLInputElement>('dialog input[type="file"]');
  if (!input) throw new Error('no file input');
  await userEvent.upload(input, new File(['quarterly'], 'report.txt', { type: 'text/plain' }));
  const schedule = await screen.findByRole('button', { name: 'Schedule' });
  // It stays focusable, so the reason is read with it, and does nothing.
  expect(schedule).toHaveAttribute('aria-disabled', 'true');
  expect(schedule).toBeEnabled();
  expect(screen.getByText('Schedule needs text with the files.')).toBeVisible();
  expect(schedule).toHaveAccessibleDescription('Schedule needs text with the files.');
  await userEvent.click(schedule);
  expect(screen.getByText('report.txt')).toBeVisible();
  await userEvent.type(field, 'The report');
  expect(schedule).not.toHaveAttribute('aria-disabled');
  expect(screen.queryByText('Schedule needs text with the files.')).toBeNull();
});

test('the time and the priority chosen outlive the composer, not the account', async () => {
  renderChat(`/channels/${general}`);
  let field = await composer();
  await userEvent.click((await openSheet()).getByRole('button', { name: 'Priority…' }));
  await userEvent.click(await screen.findByRole('menuitemradio', { name: 'Urgent', hidden: true }));
  await expectClosed(field);
  await sendTomorrow(field);
  // The phone and desk layouts mount the composer anew, as when it turns.
  cleanup();
  renderChat(`/channels/${general}`);
  field = await composer();
  expect(await screen.findByText(/^Sends /)).toBeInTheDocument();
  expect(screen.getByText('Urgent')).toBeInTheDocument();
  // Signing out forgets them.
  cleanup();
  await forgetAccount(new QueryClient());
  renderChat(`/channels/${general}`);
  await composer();
  expect(screen.queryByText(/^Sends /)).toBeNull();
  expect(screen.queryByText('Urgent')).toBeNull();
});

test('what "+" opened stays open as it is when the phone is turned', async () => {
  const touch = '(pointer: coarse), (max-width: 720px)';
  const turn = matchOnly(touch, '(max-width: 720px)');
  renderChat(`/channels/${general}`);
  await composer();
  await openSheet();
  const sheet = screen.getByRole('dialog', { name: 'Add' });
  turn(touch);
  expect(sheet).toBeInTheDocument();
  expect(within(sheet).getByRole('button', { name: 'Attach files' })).toBeInTheDocument();
});
