// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { act, screen, waitFor, within } from '@testing-library/react';
import { useQueryClient } from '@tanstack/react-query';
import { Outlet } from '@tanstack/react-router';
import { userEvent } from '@testing-library/user-event';
import { chooseFilter } from '../../../../test/filters';
import { matchOnly } from '../../../../test/media';

import { state } from '../../mocks/chatState';
import {
  channelDetailsPage,
  chatPages,
  chooseChannelAction,
  engineering,
  general,
  renderChat,
} from '../../testing';

// A channel's details page (CHAT-8) on the mocks, signed in as Ada, an
// admin who owns #general.

const pages = [...chatPages, channelDetailsPage];
const channel = (id: string) => state.channels.find((c) => c.id === id);

/** Stands in for realtime, which the tests do not run: refetches all. */
function Refetching() {
  const client = useQueryClient();
  return (
    <>
      <button type="button" onClick={() => void client.invalidateQueries()}>
        refetch
      </button>
      <Outlet />
    </>
  );
}

test('the header opens the details, where an owner describes the channel', async () => {
  const router = renderChat(`/channels/${general}`, pages);
  await userEvent.click(await screen.findByRole('link', { name: 'Details' }));
  expect(router.state.location.pathname).toBe(`/channels/${general}/details`);
  expect(
    await screen.findByRole('heading', { name: 'Details of #general', level: 1 }),
  ).toBeInTheDocument();
  // The facts read until Edit switches them to the form.
  expect(await screen.findByRole('link', { name: 'About', current: 'page' })).toBeInTheDocument();
  const about = within(screen.getByRole('region', { name: 'Name, topic and description' }));
  await userEvent.click(about.getByRole('button', { name: 'Edit' }));
  const description = about.getByRole('textbox', { name: 'Description' });
  await userEvent.type(description, 'Announcements for everyone');
  await userEvent.click(about.getByRole('button', { name: 'Save' }));
  expect(
    await about.findByText('Announcements for everyone', { selector: '.details-description' }),
  ).toBeInTheDocument();
  await waitFor(() => {
    expect(about.getByRole('button', { name: 'Edit' })).toHaveFocus();
  });
  expect(channel(general)?.description).toBe('Announcements for everyone');
});

test('a public channel is made private after a confirmation, and made a default one', async () => {
  renderChat(`/channels/${general}/details`, pages);
  const options = within(await screen.findByRole('region', { name: 'Settings' }));
  await userEvent.click(options.getByRole('button', { name: 'Edit' }));
  await userEvent.click(options.getByRole('checkbox', { name: /Default channel/ }));
  await userEvent.click(options.getByRole('button', { name: 'Save' }));
  await waitFor(() => {
    expect(channel(general)?.isDefault).toBe(true);
  });
  expect(await options.findByText('Yes')).toBeInTheDocument();
  await userEvent.click(await screen.findByRole('button', { name: 'Make private' }));
  const confirm = await screen.findByRole('dialog', { name: 'Make #general private?' });
  await userEvent.click(within(confirm).getByRole('button', { name: 'Make private' }));
  expect(await screen.findByText(/^This channel is private/)).toBeInTheDocument();
  expect(channel(general)).toMatchObject({ kind: 'private', isDefault: false });
  expect(screen.queryByText('Default channel')).not.toBeInTheDocument();
});

test('a channel is archived and unarchived from its danger zone, after a confirmation', async () => {
  renderChat(`/channels/${general}/details`, pages);
  const confirm = async (name: string) => {
    await userEvent.click(await screen.findByRole('button', { name }));
    const dialog = await screen.findByRole('dialog');
    await userEvent.click(within(dialog).getByRole('button', { name }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });
  };
  await confirm('Archive channel');
  expect(channel(general)?.archived).toBe(true);
  await confirm('Unarchive channel');
  expect(channel(general)?.archived).toBe(false);
});

test('leaving from the danger zone asks first', async () => {
  renderChat(`/channels/${general}/details`, pages);
  await userEvent.click(await screen.findByRole('button', { name: 'Leave channel' }));
  const dialog = await screen.findByRole('dialog');
  expect(within(dialog).getByText(/Leave #general/)).toBeInTheDocument();
  await userEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
  await waitFor(() => {
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });
  expect(screen.getByRole('button', { name: 'Leave channel' })).toBeInTheDocument();
});

test('the files tab lists the channel files by kind', async () => {
  renderChat(`/channels/${engineering}/details`, pages);
  await userEvent.click(await screen.findByRole('link', { name: 'Files' }));
  const files = await screen.findByRole('list', { name: 'Files' });
  expect(await within(files).findByText('release-checklist-v0.4.pdf')).toBeInTheDocument();
  expect(
    within(files).getByRole('link', { name: 'Download release-checklist-v0.4.pdf' }),
  ).toBeInTheDocument();
  expect(within(files).getAllByText(/ · .+, /).length).toBeGreaterThan(0);
  await chooseFilter('Kind', 'Documents');
  await waitFor(() => {
    expect(screen.queryByRole('img', { name: /build-times/ })).not.toBeInTheDocument();
  });
  expect(screen.getByText('release-checklist-v0.4.pdf')).toBeInTheDocument();
  await chooseFilter('Kind', 'Videos');
  expect(await screen.findByText('No files here yet')).toBeInTheDocument();
});

/** Opens the channel's Agents tab, where its AI settings are, from its page. */
async function openAiTab() {
  await userEvent.click(screen.getByRole('link', { name: 'Details' }));
  await userEvent.click(await screen.findByRole('link', { name: 'Agents' }));
  return within(await screen.findByRole('region', { name: 'What assistants do here' }));
}

test('an admin chooses what assistants do on the AI tab, and the header shows who reads along', async () => {
  renderChat(`/channels/${engineering}`, pages);
  expect(await screen.findByText('Release Helper reads along')).toBeInTheDocument();
  const options = await openAiTab();
  expect(await options.findByText('Release Helper reads every message')).toBeInTheDocument();
  await userEvent.click(options.getByRole('button', { name: 'Edit' }));
  const mode = options.getByRole('combobox', { name: /Assistants/ });
  expect(mode).toHaveValue(`observe:${channel(engineering)?.observerId ?? ''}`);
  await userEvent.selectOptions(mode, 'off');
  // Choosing applies nothing yet (WCAG 3.2.2); Save does.
  expect(channel(engineering)).toMatchObject({ assistantMode: 'observe' });
  await userEvent.click(options.getByRole('button', { name: 'Save' }));
  await waitFor(() => {
    expect(channel(engineering)).toMatchObject({ assistantMode: 'off' });
  });
  expect(await options.findByText('Off: no AI in this channel')).toBeInTheDocument();
  await waitFor(() => {
    expect(options.getByRole('button', { name: 'Edit' })).toHaveFocus();
  });
  expect(channel(engineering)).toMatchObject({ assistantMode: 'off' });
  expect(channel(engineering)?.observerId).toBeUndefined();
});

test('a paused observer shows until when, and reads along again once it ends', async () => {
  const c = channel(engineering);
  if (!c) throw new Error('no #engineering');
  vi.useFakeTimers({ shouldAdvanceTime: true });
  try {
    c.observePausedUntil = new Date(Date.now() + 60 * 60_000).toISOString();
    renderChat(`/channels/${engineering}`, pages);
    expect(
      await screen.findByText(/^Release Helper reads along, paused until /),
    ).toBeInTheDocument();
    act(() => {
      vi.advanceTimersByTime(60 * 60_000 + 1);
    });
    expect(await screen.findByText('Release Helper reads along')).toBeInTheDocument();
  } finally {
    vi.useRealTimers();
  }
});

test('a pause for billing says so, and an unlisted observer stays a choice', async () => {
  const c = channel(engineering);
  if (!c) throw new Error('no #engineering');
  c.observerId = '0193a5d0-0000-7000-8000-00000000ffff';
  c.observePausedUntil = new Date(Date.now() + 24 * 60 * 60_000).toISOString();
  c.observePauseReason = 'spendingLimit';
  renderChat(`/channels/${engineering}`, pages);
  expect(
    await screen.findByText('An assistant reads along, paused: spending limit reached'),
  ).toBeInTheDocument();
  await userEvent.click((await openAiTab()).getByRole('button', { name: 'Edit' }));
  const mode = await screen.findByRole('combobox', { name: /Assistants/ });
  expect(mode).toHaveValue(`observe:${c.observerId}`);
  expect(
    screen.getByRole('option', { name: 'An assistant reads every message' }),
  ).toBeInTheDocument();
});

test('Resume now ends a pause for billing, and the settings follow changes elsewhere', async () => {
  const c = channel(engineering);
  if (!c) throw new Error('no #engineering');
  c.observePausedUntil = new Date(Date.now() + 60 * 60_000).toISOString();
  c.observePauseReason = 'billing';
  renderChat(`/channels/${engineering}`, pages, Refetching);
  expect(
    await screen.findByText('Release Helper reads along, paused: no key can pay'),
  ).toBeInTheDocument();
  await userEvent.click((await openAiTab()).getByRole('button', { name: 'Resume now' }));
  await waitFor(() => {
    expect(screen.queryByRole('button', { name: 'Resume now' })).not.toBeInTheDocument();
  });
  expect(channel(engineering)?.observePausedUntil).toBeUndefined();
  // Another admin switches it off.
  c.assistantMode = 'off';
  delete c.observerId;
  // What channel.updated does: the channel is fetched again.
  await userEvent.click(screen.getByRole('button', { name: 'refetch' }));
  expect(await screen.findByText('Off: no AI in this channel')).toBeInTheDocument();
});

test('a direct conversation has nothing to describe, so its details open on the members', async () => {
  const direct = state.channels.find((c) => c.kind === 'direct');
  renderChat(`/channels/${direct?.id ?? ''}/details`, pages);
  expect(await screen.findByRole('link', { name: 'Members', current: 'page' })).toBeInTheDocument();
  expect(screen.queryByRole('link', { name: 'About' })).not.toBeInTheDocument();
  expect(await screen.findByText('Bob')).toBeInTheDocument();
});

test('the name opens the conversation’s menu: notifications and its place as submenus, and leaving', async () => {
  renderChat(`/channels/${general}`, pages);
  await userEvent.click(await screen.findByRole('button', { name: '#general' }));
  const menu = await screen.findByRole('menu');
  const item = (name: string | RegExp) => within(menu).findByRole('menuitem', { name });
  for (const name of [/^Notify me about/, /^Move to/, 'Mute', 'Leave channel', 'Archive channel']) {
    expect(await item(name)).toBeInTheDocument();
  }
  // Members and the details are the header's buttons, and on a desk the
  // pins and files too: the menu does not repeat them.
  for (const name of ['View info', 'Members', /^Pinned messages/, 'Files', 'Add to favorites']) {
    expect(within(menu).queryByRole('menuitem', { name })).toBeNull();
  }
  // "Move to" names where it is now, and opens its sections beside it.
  const moveTo = await item(/^Move to/);
  expect(moveTo).toHaveTextContent('Channels');
  expect(moveTo).toHaveAttribute('aria-haspopup', 'menu');
  await userEvent.click(moveTo);
  const places = await within(menu).findByRole('menu', { name: 'Move to' });
  expect(
    within(places).getByRole('menuitemradio', { name: 'Channels', checked: true }),
  ).toBeInTheDocument();
  expect(await item(/^Notify me about/)).toHaveTextContent('As set for me');
});

test('on a phone, whose header has no room for them, the menu holds the pins and files', async () => {
  matchOnly('(max-width: 720px)');
  const router = renderChat(`/channels/${general}`, pages);
  await userEvent.click(await screen.findByRole('button', { name: '#general' }));
  const menu = await screen.findByRole('menu');
  expect(
    await within(menu).findByRole('menuitem', { name: /^Pinned messages/ }),
  ).toBeInTheDocument();
  await userEvent.click(within(menu).getByRole('menuitem', { name: 'Files' }));
  expect(router.state.location.pathname).toBe(`/channels/${general}/details/files`);
});

test('on a phone the details have one top bar: back to the list from a part, to the conversation from it', async () => {
  matchOnly('(max-width: 720px)');
  const router = renderChat(`/channels/${general}/details/files`, pages);
  expect(await screen.findByRole('heading', { level: 1, name: 'Files' })).toBeInTheDocument();
  expect(screen.queryByRole('heading', { level: 2, name: 'Files' })).toBeNull();
  expect(screen.queryByRole('link', { name: 'Back to #general' })).toBeNull();
  await userEvent.click(screen.getByRole('link', { name: 'Channel details' }));
  expect(
    await screen.findByRole('heading', { level: 1, name: 'Details of #general' }),
  ).toBeInTheDocument();
  await userEvent.click(screen.getByRole('link', { name: 'Back to #general' }));
  expect(router.state.location.pathname).toBe(`/channels/${general}`);
});

test('archiving from the menu asks first', async () => {
  renderChat(`/channels/${general}`, pages);
  await chooseChannelAction('#general', 'Archive channel');
  const dialog = await screen.findByRole('dialog', { name: 'Archive #general?' });
  await userEvent.click(within(dialog).getByRole('button', { name: 'Archive channel' }));
  await waitFor(() => {
    expect(channel(general)?.archived).toBe(true);
  });
});
