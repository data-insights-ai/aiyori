// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { render, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { state } from '../../mocks/chatState';
import { general, openMessageMenu, renderChat } from '../../testing';
import { matches } from './shortcuts';
import { ShortcutsHelp } from './ShortcutsHelp';

async function welcome() {
  const feed = await screen.findByRole('feed', { name: 'Messages' });
  const item = (await within(feed).findByText(/Welcome to/)).closest('article');
  if (!item) throw new Error('no welcome message');
  return item;
}

test('a shortcut is its key, with Shift or without', () => {
  const key = (key: string, shiftKey = false) => new KeyboardEvent('keydown', { key, shiftKey });
  expect(matches({ key: 'f' }, key('f'))).toBe(true);
  expect(matches({ key: 'f' }, key('F', true))).toBe(false);
  expect(matches({ key: 'f', shift: true }, key('F', true))).toBe(true);
  expect(matches({ key: 'Delete' }, key('Delete'))).toBe(true);
  expect(matches(undefined, key('f'))).toBe(false);
});

test('the "…" menu shows each action\'s key, and the key acts on the focused message', async () => {
  renderChat(`/channels/${general}`);
  const item = await welcome();
  const menu = await openMessageMenu(item);
  const copy = within(menu).getByRole('menuitem', { name: 'Copy link' });
  expect(within(copy).getByText('K')).toBeInTheDocument();
  await userEvent.click(within(item).getByRole('button', { name: 'More actions' }));

  item.focus();
  await userEvent.keyboard('u');
  await waitFor(() => {
    expect(state.reads.get(general)).toBe('');
  });
});

test('a key typed in the composer stays text', async () => {
  const writeText = vi.fn(() => Promise.resolve());
  Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
  renderChat(`/channels/${general}`);
  await welcome();
  await userEvent.type(await screen.findByRole('textbox', { name: 'Message #general' }), 'k');
  expect(writeText).not.toHaveBeenCalled();
});

test('Remind opens its times in a submenu beside it, and each command shows its key', async () => {
  renderChat(`/channels/${general}`);
  const menu = await openMessageMenu(await welcome());
  expect(within(menu).getByRole('menuitem', { name: 'Copy link' })).toHaveAttribute(
    'aria-keyshortcuts',
    'K',
  );
  const remind = within(menu).getByRole('menuitem', { name: 'Remind' });
  expect(remind).toHaveAttribute('aria-haspopup', 'menu');
  await userEvent.click(remind);
  const times = await within(menu).findByRole('group', {
    name: 'Set a reminder for:',
  });
  for (const name of ['In 30 minutes', 'In 1 hour', 'In 2 hours'])
    expect(within(times).getByRole('menuitem', { name })).toBeInTheDocument();
  await userEvent.click(remind);
  await waitFor(() => {
    expect(within(menu).queryByRole('group', { name: 'Set a reminder for:' })).toBeNull();
  });
});

test('Ctrl+/ lists the keyboard shortcuts, with Shift too where the layout needs it', async () => {
  render(<ShortcutsHelp />);
  // "/" is Shift+7 on a German or Spanish keyboard.
  await userEvent.keyboard('{Control>}{Shift>}/{/Shift}{/Control}');
  const help = await screen.findByRole('dialog', { name: 'Keyboard shortcuts' });
  expect(within(help).getByText('Forward (the focused message)')).toBeInTheDocument();
  expect(within(help).getByText('Jump to a conversation')).toBeInTheDocument();
});

test('a key acts on the focused message only, not on one under the pointer', async () => {
  renderChat(`/channels/${general}`);
  const item = await welcome();
  await userEvent.hover(item);
  await userEvent.keyboard('u');
  expect(state.reads.get(general)).not.toBe('');
});
