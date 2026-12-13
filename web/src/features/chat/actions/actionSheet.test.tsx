// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { engineering, general, renderChat } from '../testing';
import { matchOnly } from '../../../test/media';

// A message's actions on a touch screen: the action sheet a long press
// opens, and the hidden button for screen readers and keyboards; on the
// mocks, signed in as Ada.
beforeEach(() => {
  matchOnly('(pointer: coarse), (max-width: 720px)');
});
afterEach(() => {
  vi.useRealTimers();
  Reflect.deleteProperty(navigator, 'vibrate');
});

async function article(text: string) {
  const feed = await screen.findByRole('feed', { name: 'Messages' });
  const item = (await within(feed).findByText(text)).closest('article');
  if (!item) throw new Error(`no message ${text}`);
  return item;
}

const sheet = () => screen.findByRole('dialog', { name: 'Message actions' });

/** Carla's message in #general: its text and its row. */
async function calendarNote() {
  const item = await article('Thanks, Carla. I put it in the calendar.');
  const text = within(item).getByText('Thanks, Carla. I put it in the calendar.');
  return { text, message: text.closest('.msg') };
}

/** A device that vibrates, to count its ticks. */
function stubVibrate() {
  const vibrate = vi.fn(() => true);
  Object.defineProperty(navigator, 'vibrate', { value: vibrate, configurable: true });
  return vibrate;
}

test('its one button opens the sheet: quick reactions, then every action a row', async () => {
  renderChat(`/channels/${general}`);
  const item = await article('Thanks, Carla. I put it in the calendar.');
  // No quick reactions on the message: they are in the sheet.
  expect(
    within(item)
      .getAllByRole('button')
      .filter((b) => b.closest('.msg-actions'))
      .map((b) => b.getAttribute('aria-label')),
  ).toEqual(['Message actions']);
  await userEvent.click(within(item).getByRole('button', { name: 'Message actions' }));
  const opened = within(await sheet());
  expect(opened.getByRole('group', { name: 'Reactions' })).toBeInTheDocument();
  const menu = opened.getByRole('menu', { name: 'More actions' });
  expect(within(menu).getByRole('menuitem', { name: /Forward/ })).toBeInTheDocument();
  // The keys move through the rows as in the menu.
  const items = within(menu).getAllByRole('menuitem');
  items[0]?.focus();
  await userEvent.keyboard('{ArrowDown}');
  expect(items[1]).toHaveFocus();

  await userEvent.click(opened.getByRole('button', { name: /^React with thumbs up/ }));
  await waitFor(() => {
    expect(screen.queryByRole('dialog', { name: 'Message actions' })).not.toBeInTheDocument();
  });
});

test('a long press opens the sheet at once and holds the message; the tap it ends opens nothing', async () => {
  renderChat(`/channels/${general}`);
  const { text, message } = await calendarNote();
  const vibrate = stubVibrate();
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
  fireEvent.touchStart(text, { touches: [{ clientX: 10, clientY: 10 }] });
  // No text selection or callout while the finger rests, and only then.
  expect(message).toHaveClass('is-pressing');
  act(() => {
    vi.advanceTimersByTime(500);
  });
  fireEvent.touchEnd(text);
  vi.useRealTimers();
  expect(await sheet()).toBeInTheDocument();
  expect(vibrate).toHaveBeenCalledWith(10);
  expect(message).not.toHaveClass('is-pressing');
  expect(message).toHaveClass('is-held');

  // A finger that moves scrolls instead.
  await userEvent.click(within(await sheet()).getByRole('button', { name: 'Close' }));
  await waitFor(() => {
    expect(screen.queryByRole('dialog', { name: 'Message actions' })).not.toBeInTheDocument();
  });
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
  fireEvent.touchStart(text, { touches: [{ clientX: 10, clientY: 10 }] });
  fireEvent.touchMove(text, { touches: [{ clientX: 10, clientY: 40 }] });
  act(() => {
    vi.advanceTimersByTime(500);
  });
  vi.useRealTimers();
  expect(screen.queryByRole('dialog', { name: 'Message actions' })).not.toBeInTheDocument();
});

test('a tap moved onto a mention the finger did not touch opens nothing', async () => {
  renderChat(`/channels/${engineering}`);
  const feed = await screen.findByRole('feed', { name: 'Messages' });
  const chip = await within(feed).findByRole('button', { name: '@Devika Rao' });
  const row = chip.closest('article');
  // jsdom lays nothing out: the chip's box is at 0,0, the finger far off.
  fireEvent.touchStart(chip, { touches: [{ clientX: 200, clientY: 200 }] });
  fireEvent.touchEnd(chip);
  fireEvent.click(chip);
  expect(screen.queryByRole('link', { name: 'View profile' })).not.toBeInTheDocument();
  expect(row).not.toHaveFocus();
});

/** A finger from `from` through `path`, let go at its end. */
function drag(target: Element, from: [number, number], ...path: [number, number][]) {
  const touch = ([clientX, clientY]: [number, number]) => ({ touches: [{ clientX, clientY }] });
  fireEvent.touchStart(target, touch(from));
  for (const at of path) fireEvent.touchMove(target, touch(at));
  fireEvent.touchEnd(target);
}

test('a swipe to the right replies in the thread, its field focused, with one tick', async () => {
  const router = renderChat(`/channels/${general}`);
  const { text, message } = await calendarNote();
  const vibrate = stubVibrate();
  fireEvent.touchStart(text, { touches: [{ clientX: 60, clientY: 10 }] });
  fireEvent.touchMove(text, { touches: [{ clientX: 100, clientY: 12 }] });
  // The message follows the finger; its arrow fills toward the threshold.
  expect(message).toHaveClass('is-swiping');
  expect(message).not.toHaveClass('is-armed');
  fireEvent.touchMove(text, { touches: [{ clientX: 130, clientY: 12 }] });
  fireEvent.touchMove(text, { touches: [{ clientX: 150, clientY: 12 }] });
  expect(message).toHaveClass('is-armed');
  expect(vibrate).toHaveBeenCalledTimes(1);
  fireEvent.touchEnd(text);
  expect(message).not.toHaveClass('is-swiping');
  await waitFor(() => {
    expect(router.state.location.search).toEqual({ thread: expect.any(String) as string });
  });
  const thread = await screen.findByRole('region', { name: 'Thread' });
  await waitFor(() => {
    expect(within(thread).getByLabelText('Message the thread')).toHaveFocus();
  });
  expect(screen.queryByRole('dialog', { name: 'Message actions' })).not.toBeInTheDocument();
});

test('a short swipe, a scroll, the screen edge and a long press do not reply', async () => {
  const router = renderChat(`/channels/${general}`);
  const { text, message } = await calendarNote();
  // Short of the threshold: it springs back.
  drag(text, [60, 10], [80, 10], [110, 10]);
  expect(message).toHaveClass('is-settling');
  expect(message).not.toHaveClass('is-swiping');
  // Down first, then across: a scroll.
  drag(text, [60, 10], [60, 30], [200, 30]);
  expect(message).not.toHaveClass('is-swiping');
  // From the left edge: the swipe back's.
  drag(text, [10, 10], [40, 10], [150, 10]);
  expect(message).not.toHaveClass('is-swiping');
  // A long press, then across: the sheet only.
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
  fireEvent.touchStart(text, { touches: [{ clientX: 60, clientY: 10 }] });
  act(() => {
    vi.advanceTimersByTime(500);
  });
  fireEvent.touchMove(text, { touches: [{ clientX: 200, clientY: 10 }] });
  expect(message).not.toHaveClass('is-swiping');
  fireEvent.touchEnd(text);
  vi.useRealTimers();
  expect(await sheet()).toBeInTheDocument();
  expect(router.state.location.search).toEqual({});
});
