// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Sidebar, SidebarContent, SidebarProvider } from '@data-insights-ai/ui';
import { QueryClientProvider } from '@tanstack/react-query';
import {
  Outlet,
  RouterProvider,
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
} from '@tanstack/react-router';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { createQueryClient } from '../../../app/queryClient';
import { mockAccounts, resetIdentityMock } from '../../identity/mocks/identity';
import { resetPreferencesMock } from '../../people/mocks/preferences';
import { server } from '../../../mocks/server';
import {
  conflictingSidebarChanges,
  mockSidebarFromAnotherDevice,
  refusedClosing,
} from '../mocks/sidebar';
import { emitChannelsChanged } from '../mocks/chat';
import { mockMessageFromBob } from '../mocks/fromBob';
import { newestIn, state } from '../mocks/chatState';
import { HeldDialogs } from '../../../ui/page/heldDialog';
import { SignedInTopics } from '../../../realtime/useTopic';
import { ConversationNav } from './ConversationNav';
import { engineering, general } from '../testing';

/** The sidebar beside a page that names where it is, signed in as Ada on
 * a fresh query client: each call is another device. */
function renderNav(path = '/', expanded = true) {
  resetIdentityMock(true);
  const [ada] = mockAccounts();
  if (!ada) throw new Error('no mock account');
  const root = createRootRoute({
    component: () => (
      <SidebarProvider defaultExpanded={expanded}>
        <Sidebar label="Workspace" closeLabel="Close">
          <SidebarContent>
            <HeldDialogs>
              <ConversationNav me={ada.id} />
            </HeldDialogs>
          </SidebarContent>
        </Sidebar>
        <SignedInTopics me={ada.id} />
        <Outlet />
      </SidebarProvider>
    ),
  });
  const page = (p: string) =>
    createRoute({ getParentRoute: () => root, path: p, component: () => <p>page</p> });
  const router = createRouter({
    history: createMemoryHistory({ initialEntries: [path] }),
    routeTree: root.addChildren(
      ['/', '/channels', '/channels/$channelId', '/direct/$userId', '/search'].map(page),
    ),
  });
  render(
    <QueryClientProvider client={createQueryClient()}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return router;
}

const nav = () => screen.findByRole('navigation', { name: 'Workspace' });
const group = async (name: string) =>
  within(await nav()).findByRole('group', { name: new RegExp(`^${name}`) });

/** The sections' headings in order, of those that are open. */
const headings = () =>
  within(screen.getByRole('navigation'))
    .getAllByRole('button', { expanded: true })
    .map((h) => h.textContent);

/** Opens a menu and chooses an item; a choice of a group is a radio. */
async function choose(menu: string, item: string | RegExp, role = 'menuitem') {
  await userEvent.click(await screen.findByRole('button', { name: menu }));
  await userEvent.click(await screen.findByRole(role, { name: item }));
}

test('a favorite and a section of one’s own follow the person to another device', async () => {
  renderNav();
  await within(await group('Channels')).findByRole('link', { name: /^engineering/ });
  await choose('Options for engineering', 'Favorites', 'menuitemradio');
  expect(
    await within(await group('Favorites')).findByRole('link', { name: /^engineering/ }),
  ).toBeInTheDocument();

  await userEvent.click(screen.getByRole('button', { name: 'New section' }));
  await userEvent.type(await screen.findByRole('textbox', { name: 'Name' }), 'Work{Enter}');
  await within(await group('Work')).findByRole('button', { name: 'Options for the section Work' });
  await choose('Options for design', /^Work/, 'menuitemradio');
  await within(await group('Work')).findByRole('link', { name: /^design/ });

  cleanup();
  renderNav();
  expect(
    await within(await group('Favorites')).findByRole('link', { name: /^engineering/ }),
  ).toBeInTheDocument();
  expect(within(await group('Work')).getByRole('link', { name: /^design/ })).toBeInTheDocument();
  expect(within(await group('Channels')).queryByRole('link', { name: /^design/ })).toBeNull();
});

test('a section collapses, sorts and moves, and follows a change on another device', async () => {
  renderNav();
  const channels = await group('Channels');
  await within(channels).findByRole('link', { name: /^general/ });
  const heading = within(channels).getByRole('button', { name: 'Channels' });
  await userEvent.click(heading);
  expect(heading).toHaveAttribute('aria-expanded', 'false');
  expect(within(channels).queryByRole('link', { name: /^general/ })).toBeNull();
  await userEvent.click(heading);

  await choose('Options for the section Channels', 'Unread first', 'menuitemradio');
  await waitFor(() => {
    const links = within(channels).getAllByRole('link');
    // The unread ones first: engineering and general, then design.
    expect(links.map((l) => l.textContent.replace(/\d|@/g, ''))).toEqual([
      'engineering',
      'general',
      'design',
      'Browse channels',
    ]);
  });
  await choose('Options for the section Channels', 'Move section up');
  await waitFor(() => {
    expect(headings()).toEqual(['Channels', 'Favorites', 'Direct messages']);
  });

  act(() => {
    mockSidebarFromAnotherDevice((sections) =>
      sections.map((s) => (s.kind === 'direct' ? { ...s, collapsed: true } : s)),
    );
  });
  await waitFor(() => {
    expect(
      within(screen.getByRole('group', { name: 'Direct messages' })).getByRole('button', {
        name: 'Direct messages',
      }),
    ).toHaveAttribute('aria-expanded', 'false');
  });
});

/** A drag's data, which jsdom does not have. */
function transfer() {
  const data = new Map<string, string>();
  return {
    setData: (type: string, value: string) => data.set(type, value),
    getData: (type: string) => data.get(type) ?? '',
    get types() {
      return [...data.keys()];
    },
  };
}

test('a conversation is dragged into favorites, a section to another place', async () => {
  renderNav();
  const link = await within(await group('Channels')).findByRole('link', { name: /^general/ });
  const dataTransfer = transfer();
  fireEvent.dragStart(link, { dataTransfer });
  const favorites = await group('Favorites');
  fireEvent.dragOver(favorites, { dataTransfer });
  // Passing onto an item inside keeps the ring: no flicker. (jsdom has no
  // DragEvent, whose init would carry relatedTarget.)
  const inside = within(favorites).getByRole('button', { name: /^Options for the section/ });
  fireEvent(favorites, new MouseEvent('dragleave', { bubbles: true, relatedTarget: inside }));
  expect(favorites).toHaveAttribute('data-drop', 'over');
  fireEvent.drop(favorites, { dataTransfer });
  expect(await within(favorites).findByRole('link', { name: /^general/ })).toBeInTheDocument();

  const section = transfer();
  fireEvent.dragStart(screen.getByRole('button', { name: 'Direct messages' }), {
    dataTransfer: section,
  });
  fireEvent.drop(favorites, { dataTransfer: section });
  await waitFor(() => {
    expect(headings()).toEqual(['Direct messages', 'Favorites', 'Channels']);
  });
});

test('Ctrl+K jumps to a conversation, or searches the messages', async () => {
  const router = renderNav();
  await within(await group('Channels')).findByRole('link', { name: /^engineering/ });
  await userEvent.keyboard('{Control>}k{/Control}');
  const dialog = await screen.findByRole('dialog', { name: 'Jump to' });
  expect(within(dialog).getByRole('group', { name: 'Recent' })).toBeInTheDocument();
  await userEvent.type(within(dialog).getByRole('combobox'), 'engin');
  await userEvent.keyboard('{Enter}');
  await waitFor(() => {
    expect(router.state.location.pathname).toBe(`/channels/${engineering}`);
  });
  expect(screen.queryByRole('dialog')).toBeNull();

  await userEvent.keyboard('{Control>}k{/Control}');
  const again = await screen.findByRole('dialog', { name: 'Jump to' });
  await userEvent.type(within(again).getByRole('combobox'), 'migration');
  await userEvent.click(within(again).getByRole('option', { name: /Search messages for/ }));
  expect(router.state.location.search).toEqual({ q: 'migration' });
});

test('the switcher finds a channel typed with its "#", and asks the server without it', async () => {
  const asked: (string | null)[] = [];
  const record = ({ request }: { request: Request }) => {
    const url = new URL(request.url);
    if (url.pathname.endsWith('/channel-directory')) asked.push(url.searchParams.get('q'));
  };
  server.events.on('request:start', record);
  renderNav();
  await within(await group('Channels')).findByRole('link', { name: /^engineering/ });
  await userEvent.keyboard('{Control>}k{/Control}');
  const dialog = await screen.findByRole('dialog', { name: 'Jump to' });
  await userEvent.type(within(dialog).getByRole('combobox'), '#rand');
  // Bob's #random, which the reader is not in, comes from the server.
  expect(await within(dialog).findByRole('option', { name: /random/ })).toBeInTheDocument();
  expect(asked).toContain('rand');
  expect(asked.some((q) => q?.startsWith('#'))).toBe(false);
  server.events.removeListener('request:start', record);
});

// The directory asks only for public channels here: one's private channels
// come from one's own list, archived ones stay out as before, and another's
// private channel is never found.
test("the switcher finds one's private channels, not archived or another's", async () => {
  renderNav();
  await within(await group('Channels')).findByRole('link', { name: /^engineering/ });
  await userEvent.keyboard('{Control>}k{/Control}');
  const dialog = await screen.findByRole('dialog', { name: 'Jump to' });
  const box = within(dialog).getByRole('combobox');
  await userEvent.type(box, 'desi');
  expect(await within(dialog).findByRole('option', { name: /design/ })).toBeInTheDocument();
  for (const name of ['launch', 'leadership']) {
    await userEvent.clear(box);
    await userEvent.type(box, name);
    await within(dialog).findByRole('option', { name: /Search messages for/ });
    expect(within(dialog).queryByRole('option', { name: new RegExp(`^#?${name}`) })).toBeNull();
  }
});

test('Alt+Down and Alt+Up open the next and previous conversation, Alt+Shift the unread', async () => {
  const router = renderNav(`/channels/${general}`);
  await within(await group('Channels')).findByRole('link', { name: /^general/ });
  const at = () => router.state.location.pathname;
  // By name: design, engineering, general, then the direct messages.
  await userEvent.keyboard('{Alt>}{ArrowUp}{/Alt}');
  await waitFor(() => {
    expect(at()).toBe(`/channels/${engineering}`);
  });
  await userEvent.keyboard('{Alt>}{ArrowDown}{/Alt}');
  await waitFor(() => {
    expect(at()).toBe(`/channels/${general}`);
  });
  await userEvent.keyboard('{Alt>}{Shift>}{ArrowUp}{/Shift}{/Alt}');
  await waitFor(() => {
    expect(at()).toBe(`/channels/${engineering}`);
  });
});

test('after a move or a delete from a menu, focus stays where the change is', async () => {
  renderNav();
  await within(await group('Channels')).findByRole('link', { name: /^engineering/ });
  await choose('Options for engineering', 'Favorites', 'menuitemradio');
  await within(await group('Favorites')).findByRole('button', { name: 'Options for engineering' });
  // The list may render the moved entry again; the one shown now holds focus.
  await waitFor(async () => {
    expect(
      within(await group('Favorites')).getByRole('button', { name: 'Options for engineering' }),
    ).toHaveFocus();
  });

  await choose('Options for the section Direct messages', 'Move section up');
  await waitFor(() => {
    expect(
      screen.getByRole('button', { name: 'Options for the section Direct messages' }),
    ).toHaveFocus();
  });

  await userEvent.click(screen.getByRole('button', { name: 'New section' }));
  await userEvent.type(await screen.findByRole('textbox', { name: 'Name' }), 'Later{Enter}');
  await choose('Options for the section Later', 'Delete section');
  // The section after it, direct messages since it moved up, takes focus.
  await waitFor(() => {
    expect(
      within(screen.getByRole('navigation')).getByRole('button', { name: 'Direct messages' }),
    ).toHaveFocus();
  });
});

test('Alt+Up and Down leave text fields, selects and modals alone; Ctrl+K works in a field', async () => {
  const router = renderNav(`/channels/${general}`);
  await within(await group('Channels')).findByRole('link', { name: /^general/ });
  const field = document.createElement('textarea');
  document.body.append(field);
  field.focus();
  await userEvent.keyboard('{Alt>}{ArrowUp}{/Alt}');
  expect(router.state.location.pathname).toBe(`/channels/${general}`);
  // A handler that took the key first keeps it.
  field.blur();
  const taken = (event: KeyboardEvent) => {
    event.preventDefault();
  };
  window.addEventListener('keydown', taken, { capture: true });
  await userEvent.keyboard('{Alt>}{ArrowUp}{/Alt}');
  window.removeEventListener('keydown', taken, { capture: true });
  expect(router.state.location.pathname).toBe(`/channels/${general}`);

  field.focus();
  await userEvent.keyboard('{Control>}k{/Control}');
  const dialog = await screen.findByRole('dialog', { name: 'Jump to' });
  // Behind the switcher, a modal, neither Alt+Down nor Ctrl+K act.
  await userEvent.keyboard('{Alt>}{ArrowDown}{/Alt}');
  expect(router.state.location.pathname).toBe(`/channels/${general}`);
  await userEvent.keyboard('{Escape}');
  await waitFor(() => {
    expect(dialog).not.toBeInTheDocument();
  });
  const modal = document.createElement('div');
  modal.setAttribute('aria-modal', 'true');
  document.body.append(modal);
  await userEvent.keyboard('{Control>}k{/Control}');
  expect(screen.queryByRole('dialog', { name: 'Jump to' })).toBeNull();
  modal.remove();
  field.remove();
});

test('a change made on a version another device replaced is made again on the new one', async () => {
  renderNav();
  await within(await group('Channels')).findByRole('link', { name: /^engineering/ });
  // The other device's change is not heard here before this one's.
  act(() => {
    mockSidebarFromAnotherDevice(
      (sections) => sections.map((s) => (s.kind === 'direct' ? { ...s, collapsed: true } : s)),
      { heard: false },
    );
  });
  await choose('Options for engineering', 'Favorites', 'menuitemradio');
  await within(await group('Favorites')).findByRole('link', { name: /^engineering/ });
  await waitFor(() => {
    expect(screen.getByRole('button', { name: 'Direct messages' })).toHaveAttribute(
      'aria-expanded',
      'false',
    );
  });

  server.use(conflictingSidebarChanges());
  await choose('Options for general', 'Favorites', 'menuitemradio');
  expect(await screen.findByText(/changed on another device at the same time/)).toBeInTheDocument();
  // What could not be stored is taken back.
  await waitFor(() => {
    expect(
      within(screen.getByRole('group', { name: 'Favorites' })).queryByRole('link', {
        name: /^general/,
      }),
    ).toBeNull();
  });
});

test('in the collapsed rail a section keeps its name, but no heading button or menu to tab to', async () => {
  renderNav('/', false);
  const channels = await group('Channels');
  expect(within(channels).queryByRole('button', { name: 'Channels' })).toBeNull();
  expect(screen.queryByRole('button', { name: /^Options for the section/ })).toBeNull();
});

test('a closed direct conversation leaves the sidebar until a new message arrives', async () => {
  renderNav();
  const direct = await group('Direct messages');
  const bob = await within(direct).findByRole('link', { name: /^Bob/ });
  expect(bob).toBeInTheDocument();
  await choose('Options for Bob', 'Close conversation');
  await waitFor(() => {
    expect(within(direct).queryByRole('link', { name: /^Bob/ })).not.toBeInTheDocument();
  });
  const withBob = state.channels.find(
    (c) => c.kind === 'direct' && c.directMembers?.length === 2,
  )?.id;
  act(() => {
    if (withBob) mockMessageFromBob(withBob, 'Still there?');
  });
  expect(await within(direct).findByRole('link', { name: /^Bob/ })).toBeInTheDocument();
});

test('a conversation open here that another device closes stays closed once left', async () => {
  const withBob =
    state.channels.find((c) => c.kind === 'direct' && c.directMembers?.length === 2)?.id ?? '';
  const router = renderNav(`/channels/${withBob}`);
  const direct = await group('Direct messages');
  await within(direct).findByRole('link', { name: /^Bob/ });
  let refetched = 0;
  const heard = ({ request }: { request: Request }) => {
    if (request.method === 'GET' && new URL(request.url).pathname.endsWith('/channels'))
      refetched++;
  };
  server.events.on('response:mocked', heard);
  act(() => {
    state.hidden.set(withBob, newestIn(withBob));
    emitChannelsChanged(withBob);
  });
  await waitFor(() => {
    expect(refetched).toBeGreaterThan(0);
  });
  server.events.removeListener('response:mocked', heard);
  // The list that says it is closed reached this device, which shows it
  // while it is open here; only opening it again would show it.
  await act(async () => {});
  expect(within(direct).getByRole('link', { name: /^Bob/ })).toBeInTheDocument();
  await act(() => router.navigate({ to: '/channels' }));
  await waitFor(() => {
    expect(within(direct).queryByRole('link', { name: /^Bob/ })).not.toBeInTheDocument();
  });
  expect(state.hidden.has(withBob)).toBe(true);
});

test('a conversation that cannot be closed says why in the sidebar', async () => {
  server.use(refusedClosing());
  renderNav();
  await within(await group('Direct messages')).findByRole('link', { name: /^Bob/ });
  await choose('Options for Bob', 'Close conversation');
  expect(
    await screen.findByText(
      'Only a direct or group conversation can be closed; a channel is left instead.',
    ),
  ).toBeInTheDocument();
});

test('with unread conversations grouped, a new message moves its channel to Unreads', async () => {
  resetPreferencesMock({ unreadSection: true });
  renderNav();
  // The seed's unread #engineering is there from the start.
  const unreads = await group('Unreads');
  await within(unreads).findByRole('link', { name: /^engineering/ });
  await within(await group('Channels')).findByRole('link', { name: /^design/ });
  const design = state.channels.find((x) => x.name === 'design')?.id ?? '';
  act(() => {
    mockMessageFromBob(design, 'Look at this');
  });
  expect(await within(unreads).findByRole('link', { name: /^design/ })).toBeInTheDocument();
  expect(within(await group('Channels')).queryByRole('link', { name: /^design/ })).toBeNull();
});

test('the + at the channels heading browses or creates channels', async () => {
  const router = renderNav();
  await choose('Add channels', 'Create a channel');
  expect(await screen.findByRole('dialog', { name: 'Create a channel' })).toBeInTheDocument();
  await userEvent.keyboard('{Escape}');
  await choose('Add channels', 'Browse channels');
  await waitFor(() => {
    expect(router.state.location.pathname).toBe('/channels');
  });
});
