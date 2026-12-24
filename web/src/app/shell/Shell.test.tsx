// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { hashKey, QueryClientProvider } from '@tanstack/react-query';
import {
  RouterProvider,
  createMemoryHistory,
  createRootRoute,
  createRouter,
} from '@tanstack/react-router';
import { useState } from 'react';
import { act, cleanup, render, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { matchOnly } from '../../test/media';

import { mockAddedByBob } from '../../features/chat/mocks/chat';
import { state } from '../../features/chat/mocks/chatState';
import { mockAccounts, resetIdentityMock } from '../../features/identity/mocks/identity';
import { api } from '../../api/client';
import { server } from '../../mocks/server';
import { failingPreferenceChanges } from '../../features/people/mocks/preferences';
import { mockRealtime } from '../../mocks/realtime';
import { notifyState } from '../../features/notify/mocks/notifyState';
import { notifyKeys } from '../../features/notify';
import { createQueryClient } from '../queryClient';
import { SideDialog } from '../../ui/page/dialogs';
import { SignedInTopics } from '../../realtime/useTopic';
import { updateStore } from '../../worker/register';
import { UpdateDialog } from '../../worker/WorkerNotices';
import { Shell } from './Shell';

/** The shell around a placeholder page at path, signed in as Ada. */
/** The router of the shell last rendered. */
let history = createMemoryHistory();

function renderShell(path = '/', client = createQueryClient(), page = <h1>Page</h1>) {
  resetIdentityMock(true);
  const [ada] = mockAccounts();
  if (!ada) throw new Error('no mock account');
  const router = createRouter({
    history: (history = createMemoryHistory({ initialEntries: [path] })),
    routeTree: createRootRoute({
      component: () => (
        <Shell me={ada}>
          <SignedInTopics me={ada.id} />
          {page}
        </Shell>
      ),
    }),
  });
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
      <UpdateDialog />
    </QueryClientProvider>,
  );
  return { ada, client };
}

test('the sidebar says a channel has unread messages and counts those of a direct conversation and the mentions', async () => {
  renderShell();
  const nav = await screen.findByRole('navigation', { name: 'Workspace' });
  const channels = within(nav).getByRole('group', { name: 'Channels' });
  // The keyword question in #general (the notify seed) is unread; a
  // channel does not count its unread messages (ADR 0032).
  expect(
    await within(channels).findByRole('link', { name: /^general/ }),
  ).toHaveAccessibleDescription('Unread messages');
  const engineering = within(channels).getByRole('link', { name: /^engineering/ });
  expect(engineering).toHaveAccessibleDescription('Unread messages, 1 mention of you');
  expect(engineering).toHaveTextContent('@1');
  // The seeded draft in #design shows as a pencil and is its description.
  const design = within(channels).getByRole('link', { name: /^design/ });
  await waitFor(() => {
    expect(design).toHaveAccessibleDescription('Draft');
  });
  expect(await within(nav).findByRole('link', { name: /^Reminders/ })).toHaveAccessibleDescription(
    '1 reminder due',
  );
  expect(within(nav).getByRole('link', { name: /^Scheduled/ })).toHaveAccessibleDescription(
    '2 messages not sent',
  );
  expect(within(channels).getByRole('link', { name: 'design' })).toBeInTheDocument();
  const direct = within(nav).getByRole('group', { name: 'Direct messages' });
  // Bob's presence is part of the description, after the unread count.
  await waitFor(() => {
    expect(within(direct).getByRole('link', { name: /^Bob/ })).toHaveAccessibleDescription(
      '1 unread message, Online',
    );
  });
  expect(within(nav).getByRole('link', { name: 'Saved' })).toBeInTheDocument();
  expect(within(direct).getByRole('link', { name: 'Carla Reyes, Devika Rao' })).toBeInTheDocument();
  expect(within(nav).getByRole('link', { name: 'Administration' })).toBeInTheDocument();
});

/** Opens the account menu under the person's name. */
async function openAccountMenu(name: string) {
  const nav = await screen.findByRole('navigation', { name: 'Workspace' });
  const trigger = within(nav).getByRole('button', { name, description: 'Your account' });
  expect(trigger).toHaveAttribute('aria-haspopup', 'menu');
  await userEvent.click(trigger);
  const menu = await screen.findByRole('menu');
  expect(menu).toHaveAttribute('aria-label', 'Your account');
  return { nav, trigger, menu };
}

test('the bottom of the sidebar holds the account menu, the settings and the administration', async () => {
  const { ada } = renderShell();
  const { nav, trigger, menu } = await openAccountMenu(ada.displayName);
  expect(trigger).toHaveAttribute('aria-expanded', 'true');
  const items = within(menu).getAllByRole('menuitem');
  expect(items.map((i) => i.textContent)).toEqual([
    'Set a status',
    'Sign out',
    'Sign out and forget this device',
  ]);
  expect(within(menu).getByRole('group', { name: 'Theme' })).toBeInTheDocument();
  expect(within(menu).getByRole('menuitemradio', { name: 'Auto' })).toHaveAttribute(
    'aria-checked',
    'true',
  );
  await userEvent.click(trigger);
  expect(screen.queryByRole('menu')).not.toBeInTheDocument();
  // The status, the theme and signing out are no longer items of their own.
  for (const gone of [/status/i, /^Theme/, /^Sign out/])
    expect(within(nav).queryByRole('button', { name: gone })).not.toBeInTheDocument();
  expect(within(nav).getByRole('link', { name: 'Settings' })).toBeInTheDocument();
});

test('after "Later", the collapsed rail still offers the waiting version', async () => {
  renderShell();
  await screen.findByRole('navigation', { name: 'Workspace' });
  act(() => {
    updateStore.set('reload');
  });
  const dialog = await screen.findByRole('dialog', { name: 'New version available' });
  await userEvent.click(within(dialog).getByRole('button', { name: 'Later' }));
  // Open, the sidebar's foot has the link under the version (AppVersion),
  // not a menu item; the rail has the item.
  const item = () =>
    screen.queryAllByRole('button', { name: 'Load the new version' }).find((b) => b.closest('li'));
  expect(item()).toBeUndefined();
  await userEvent.click(screen.getByRole('button', { name: 'Show or hide the navigation' }));
  expect(item()).toBeVisible();
});

test('a status is set from the account menu, which then shows it', async () => {
  const { ada } = renderShell();
  const first = await openAccountMenu(ada.displayName);
  await userEvent.click(within(first.menu).getByRole('menuitem', { name: 'Set a status' }));
  const dialog = await screen.findByRole('dialog', { name: 'Your status' });
  await userEvent.click(within(dialog).getByRole('button', { name: 'Use 🚀' }));
  await userEvent.type(within(dialog).getByLabelText('What are you up to?'), 'Shipping');
  await userEvent.selectOptions(within(dialog).getByLabelText('Clear after'), '1h');
  await userEvent.click(within(dialog).getByRole('button', { name: 'Save status' }));
  await waitFor(() => {
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });
  const { menu } = await openAccountMenu(ada.displayName);
  expect(
    await within(menu).findByRole('menuitem', {
      name: /^Status: \u2068🚀 Shipping\u2069$/u,
    }),
  ).toBeInTheDocument();
});

test('a theme the server refuses is undone and said beside the menu', async () => {
  server.use(failingPreferenceChanges());
  const { ada } = renderShell();
  const { nav, menu } = await openAccountMenu(ada.displayName);
  await userEvent.click(within(menu).getByRole('menuitemradio', { name: 'Dark' }));
  expect(await within(nav).findByRole('alert')).toHaveTextContent('Something went wrong');
  const again = await openAccountMenu(ada.displayName);
  expect(within(again.menu).getByRole('menuitemradio', { name: 'Auto' })).toHaveAttribute(
    'aria-checked',
    'true',
  );
});

test('a channel one is added to appears without reload', async () => {
  const { ada: me } = renderShell();
  const random = state.channels.find((c) => c.name === 'random');
  if (!random) throw new Error('no #random in the mock');
  const nav = await screen.findByRole('navigation', { name: 'Workspace' });
  await within(nav).findByRole('link', { name: /^general/ });
  await waitFor(() => {
    expect(mockRealtime.topics()).toContain(`user:${me.id}`);
  });
  expect(within(nav).queryByRole('link', { name: 'random' })).not.toBeInTheDocument();
  mockAddedByBob(random.id);
  expect(await within(nav).findByRole('link', { name: 'random' })).toBeInTheDocument();
});

test('the notes to self lead the direct messages, before they were ever opened', async () => {
  const { ada } = renderShell();
  const nav = await screen.findByRole('navigation', { name: 'Workspace' });
  const direct = within(nav).getByRole('group', { name: 'Direct messages' });
  const notes = await within(direct).findByRole('link', { name: 'Ada Admin (you)' });
  expect(within(direct).getAllByRole('link')[0]).toBe(notes);
  expect(notes).toHaveAttribute('href', `/direct/${ada.id}`);
});

test('the sidebar says when one appears offline', async () => {
  notifyState.settings.appearOffline = true;
  const { ada } = renderShell();
  const nav = await screen.findByRole('navigation', { name: 'Workspace' });
  expect(
    await within(nav).findByRole('button', {
      name: new RegExp(`^${ada.displayName}`),
      description: 'Your account, You appear offline',
    }),
  ).toHaveTextContent('Offline');
});

test('at a desk a page opened from the sidebar takes the focus on its heading', async () => {
  renderShell();
  const nav = await screen.findByRole('navigation', { name: 'Workspace' });
  await userEvent.click(await within(nav).findByRole('link', { name: /^engineering/ }));
  await waitFor(() => {
    expect(screen.getByRole('heading', { level: 1, name: 'Page' })).toHaveFocus();
  });
});

test('the sidebar links the documentation, in a new tab', async () => {
  renderShell();
  const nav = await screen.findByRole('navigation', { name: 'Workspace' });
  const help = within(nav).getByRole('link', { name: 'Help', description: 'Opens in a new tab' });
  expect(help).toHaveAttribute('href', '/docs/');
  expect(help).toHaveAttribute('target', '_blank');
  expect(help).toHaveAttribute('rel', 'noopener');
});

test('on a phone the start screen is the conversation list, with a tab bar and no drawer', async () => {
  matchOnly('(max-width: 720px)');
  renderShell();
  const home = await screen.findByRole('region', { name: 'Aiyori' });
  expect(await within(home).findByRole('link', { name: /^engineering/ })).toBeInTheDocument();
  expect(within(home).getByRole('link', { name: 'Search' })).toBeInTheDocument();
  const tabs = screen.getByRole('navigation', { name: 'Sections of the app' });
  expect(within(tabs).getByRole('link', { name: 'Chats' })).toHaveAttribute('aria-current', 'page');
  expect(within(tabs).getByRole('link', { name: 'You' })).toBeInTheDocument();
  // No drawer, no bar: the list is there once.
  expect(screen.getAllByRole('link', { name: /^engineering/ })).toHaveLength(1);
  expect(screen.queryByRole('button', { name: /navigation/i })).toBeNull();
  // The link tapped goes with the list: the new screen takes the focus.
  await userEvent.click(within(home).getByRole('link', { name: /^engineering/ }));
  await waitFor(() => {
    expect(screen.getByRole('main').contains(document.activeElement)).toBe(true);
  });
  // Back on the list, the focus is on the conversation one left.
  act(() => {
    history.back();
  });
  await waitFor(() => {
    expect(document.activeElement).toHaveAccessibleName(/^engineering/);
  });
});

// Delivery's KeepPush (slot background) renews this browser's push
// subscription and then makes the stored subscriptions stale: the sign
// that the frame mounted it.
let pushKept = false;

/** A query client that tells when the stored subscriptions go stale. */
function withSubscriptions() {
  const client = createQueryClient();
  pushKept = false;
  client.getQueryCache().subscribe((event) => {
    if (
      event.type === 'updated' &&
      event.action.type === 'invalidate' &&
      event.query.queryHash === hashKey(notifyKeys.subscriptions)
    )
      pushKept = true;
  });
  return client;
}

async function expectPushKept() {
  await waitFor(() => {
    expect(pushKept).toBe(true);
  });
}

test('the desk frame keeps the push subscription fresh', async () => {
  const client = withSubscriptions();
  renderShell('/', client);
  await expectPushKept();
});

test('the phone frame keeps the push subscription fresh on every screen, not only the start', async () => {
  matchOnly('(max-width: 720px)');
  const client = withSubscriptions();
  renderShell('/threads', client);
  await expectPushKept();
});

test('on a phone a profile without a time zone takes the device’s on every screen, not only the start', async () => {
  matchOnly('(max-width: 720px)');
  const { ada } = renderShell('/threads');
  const zone = async () => {
    const path = { userId: ada.id };
    const { data } = await api.GET('/users/{userId}/profile', { params: { path } });
    return data?.timeZone;
  };
  expect(await screen.findByRole('heading', { name: 'Page' })).toBeInTheDocument();
  await waitFor(async () => {
    expect(await zone()).toBe(new Intl.DateTimeFormat().resolvedOptions().timeZone);
  });
});

/** A page with a field and a dialog that shows a secret once. */
function SecretPage() {
  const [secret, setSecret] = useState<string>();
  return (
    <>
      <h1>Page</h1>
      <input aria-label="Name" />
      <button
        onClick={() => {
          setSecret('shown-once');
        }}
      >
        Create
      </button>
      {secret !== undefined && (
        <SideDialog title="New key" onClose={() => undefined}>
          <p>{secret}</p>
          <input aria-label="Note" />
        </SideDialog>
      )}
    </>
  );
}

const phoneWidth = '(max-width: 720px)';

test.each([
  ['upright to lying', [phoneWidth], []],
  ['lying to upright', [], [phoneWidth]],
])('a phone turned from %s keeps the page, its open dialog and the focus', async (_, from, to) => {
  const turn = matchOnly(...from);
  renderShell('/settings', createQueryClient(), <SecretPage />);
  const name = await screen.findByLabelText('Name');
  await userEvent.type(name, 'Backup');
  await userEvent.click(screen.getByRole('button', { name: 'Create' }));
  const dialog = await screen.findByRole('dialog', { name: 'New key' });
  const note = within(dialog).getByLabelText('Note');
  await userEvent.type(note, 'for the server');
  const tabs = () =>
    screen.queryByRole('navigation', { name: 'Sections of the app', hidden: true });
  for (const [width, phone] of [
    [to, to.length > 0],
    [from, from.length > 0],
  ] as const) {
    turn(...width);
    expect(tabs() !== null).toBe(phone);
    expect(name).toBeInTheDocument();
    expect(name).toHaveValue('Backup');
    expect(dialog).toBeInTheDocument();
    expect(dialog).toHaveTextContent('shown-once');
    expect(note).toHaveValue('for the server');
    expect(note).toHaveFocus();
    expect(screen.getAllByRole('main', { hidden: true })).toHaveLength(1);
  }
});

test('a turned phone stays where the page was scrolled to, and the skip link leads to the page', async () => {
  let resized: () => void = () => undefined;
  vi.stubGlobal(
    'ResizeObserver',
    class {
      private readonly callback: () => void;
      constructor(callback: () => void) {
        this.callback = callback;
      }
      observe(part: Element) {
        if (part.id === 'di-content') resized = this.callback;
      }
      unobserve() {}
      disconnect() {}
    },
  );
  const turn = matchOnly(phoneWidth);
  renderShell('/settings');
  const main = await screen.findByRole('main');
  const sizes = (el: Element, scrollHeight: number) =>
    Object.defineProperty(el, 'scrollHeight', { configurable: true, value: scrollHeight });
  sizes(main, 2000);
  sizes(document.documentElement, 1000);
  onTestFinished(() => {
    Reflect.deleteProperty(document.documentElement, 'scrollHeight');
    document.documentElement.scrollTop = 0;
  });
  main.scrollTop = 500;
  main.dispatchEvent(new Event('scroll'));
  turn();
  expect(document.documentElement.scrollTop).toBe(250);
  document.documentElement.scrollTop = 100;
  window.dispatchEvent(new Event('scroll'));
  // The page grew without a scroll: the place is another share of it.
  sizes(document.documentElement, 2000);
  act(resized);
  turn(phoneWidth);
  expect(main.scrollTop).toBe(100);
  await userEvent.click(screen.getByRole('link', { name: 'Skip to the page' }));
  expect(main).toHaveFocus();
});

test.each(['/channels/c1', '/channels/c1/details/about', '/direct/u1', '/messages/m1'])(
  'on a phone %s fills the screen without the tab bar, opened there or at a desk',
  async (path) => {
    const tabs = () => screen.queryByRole('navigation', { name: 'Sections of the app' });
    const turn = matchOnly(phoneWidth);
    renderShell(path);
    await screen.findByRole('heading', { name: 'Page' });
    expect(tabs()).not.toBeInTheDocument();
    cleanup();
    turn();
    renderShell(path);
    await screen.findByRole('heading', { name: 'Page' });
    turn(phoneWidth);
    expect(screen.queryByRole('button', { name: /navigation/i })).not.toBeInTheDocument();
    expect(tabs()).not.toBeInTheDocument();
  },
);

test("what is typed in a dialog of the phone's conversation list stays when it is turned", async () => {
  const turn = matchOnly(phoneWidth);
  renderShell('/');
  const home = await screen.findByRole('region', { name: 'Aiyori' });
  await userEvent.click(await within(home).findByRole('button', { name: 'New section' }));
  const dialog = await screen.findByRole('dialog', { name: 'New section' });
  await userEvent.type(within(dialog).getByRole('textbox'), 'Clients');
  turn();
  expect(home).not.toBeInTheDocument();
  expect(within(dialog).getByRole('textbox')).toHaveValue('Clients');
  await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }));
  expect(await screen.findByRole('group', { name: 'Clients' })).toBeInTheDocument();
});

test('a drawer left open by turning the phone upright is closed when it is turned back', async () => {
  const narrow = '(max-width: 900px)';
  const turn = matchOnly(narrow);
  renderShell('/settings');
  const toggle = () => screen.findByRole('button', { name: 'Show or hide the navigation' });
  await userEvent.click(await toggle());
  await screen.findByRole('link', { name: 'Help' });
  turn(narrow, phoneWidth);
  turn(narrow);
  expect(await toggle()).toHaveAttribute('aria-expanded', 'false');
});
