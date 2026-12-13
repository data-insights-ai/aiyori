// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Test helpers for pages that show the chat, and for any page that reads
// its route: they render under a layout with the app's route id
// "signed-in", with the person's preferences applied as the app does.
import { QueryClientProvider } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import {
  RouterProvider,
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  type AnyRoute,
  type RouteComponent,
} from '@tanstack/react-router';
import { render, screen, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { matchOnly } from '../../test/media';

import { createQueryClient } from '../../app/queryClient';
import { resetIdentityMock } from '../identity/mocks/identity';
import { AppliedPreferences } from '../people/preferences/AppliedPreferences';
import { channelSearch } from './conversation/channelSearch';
import { ChannelDetailsRoute, ChannelDetailsTab } from './channels/details/ChannelDetailsRoute';
import { ChannelRoute } from './conversation/ChannelRoute';
import { ChannelsPage } from './channels/ChannelsPage';
import { NewDirectDialog } from './channels/DirectForm';
import { useMe } from '../identity';
import { ThreadsPage } from './threads/ThreadsPage';
import { SavedPage } from './organizing/SavedPage';

// The chat mock (src/features/chat/mocks/chatSeed.ts): #general is the first channel,
// #engineering the second, with its release thread, an image and a PDF.
export const general = '0193a5d0-0000-7000-9000-000000000001';
export const engineering = '0193a5d0-0000-7000-9000-000000000006';
export const releaseThread = '0193a5d0-0000-7000-9000-000000000007';

/** A page at its path, as the app routes it. */
interface TestPage {
  path: string;
  component: RouteComponent;
  validateSearch?: (search: Record<string, unknown>) => object;
  /** Pages under it, which it shows in its outlet. */
  children?: TestPage[];
}

/** The chat pages; another feature's tests add their own to them. */
/** "New message" as the sidebar opens it, as a page of its own. */
function NewMessagePage() {
  const me = useMe().data?.id ?? '';
  return <NewDirectDialog me={me} onClose={() => undefined} />;
}

export const chatPages: TestPage[] = [
  { path: '/channels', component: ChannelsPage },
  { path: '/new', component: NewMessagePage },
  { path: '/threads', component: ThreadsPage },
  { path: '/saved', component: SavedPage },
  { path: '/channels/$channelId', component: ChannelRoute, validateSearch: channelSearch },
];

/** A conversation's details with its tabs, as the app routes them. */
export const channelDetailsPage: TestPage = {
  path: '/channels/$channelId/details',
  component: ChannelDetailsRoute,
  children: [
    { path: '/', component: ChannelDetailsTab },
    { path: '$tab', component: ChannelDetailsTab },
  ],
};

/** The routes of pages under parent. */
function routesOf(parent: AnyRoute, pages: TestPage[]): AnyRoute[] {
  return pages.map((page) => {
    const route = createRoute({
      getParentRoute: () => parent,
      path: page.path,
      component: page.component,
      validateSearch: page.validateSearch ?? ((search) => search),
    });
    return page.children ? route.addChildren(routesOf(route, page.children)) : route;
  });
}

/** Renders pages at path without the shell, signed in as Ada, on a fresh
 * query client, and returns the router. The chat pages (channels, a
 * conversation, threads) by default; layout stands in for the shell's
 * parts a test needs around them. */
export function renderChat(path: string, pages: TestPage[] = chatPages, layout?: RouteComponent) {
  resetIdentityMock(true);
  const root = createRootRoute();
  const signedIn = createRoute({
    getParentRoute: () => root,
    id: 'signed-in',
    ...(layout && { component: layout }),
  });
  const router = createRouter({
    history: createMemoryHistory({ initialEntries: [path] }),
    routeTree: root.addChildren([signedIn.addChildren(routesOf(signedIn, pages))]),
  });
  render(
    <QueryClientProvider client={createQueryClient()}>
      <AppliedPreferences>
        <RouterProvider router={router} />
      </AppliedPreferences>
    </QueryClientProvider>,
  );
  return router;
}

/** Renders Page alone in a router at /, as a settings page renders,
 * signed in as Ada; before it, `before` (a realtime topic a test follows). */
export function renderPage(Page: () => ReactNode, before?: ReactNode) {
  return renderChat('/', [
    {
      path: '/',
      component: () => (
        <>
          {before}
          <Page />
        </>
      ),
    },
  ]);
}

/** Presses the bar's jump to the first unread message, once it is there. */
export async function jumpToFirstUnread() {
  await userEvent.click(
    await screen.findByRole('button', { name: 'Jump to the first unread message' }),
  );
}

/** Opens the "+" of the first composer in `scope` and returns its panel,
 * which holds the tools that add to a message (attach, send later,
 * priority, draft help). */
export async function openAdd(scope: HTMLElement = document.body) {
  const plus = (await within(scope).findAllByRole('button', { name: 'Add' }))[0];
  if (!plus) throw new Error('no composer');
  await userEvent.click(plus);
  return within(await screen.findByRole('dialog', { name: 'Add' }));
}

/** Puts text into a composer at once and sends it with Enter. A paste, not
 * typing: each typed key renders the page and saves the draft again
 * (draftTiming.delay is 0 in tests), which made a test slow on a busy
 * machine. */
export async function send(composer: HTMLElement, text: string) {
  await userEvent.click(composer);
  await userEvent.paste(text);
  await userEvent.keyboard('{Enter}');
}

/** Sends text in #engineering, opens the thread its answer opened and
 * returns queries within that thread; prepare runs once the page is up. */
export async function askInThread(text: string, prepare = () => {}) {
  renderChat(`/channels/${engineering}`);
  prepare();
  const composer = await screen.findByLabelText('Message #engineering');
  await send(composer, text);
  const list = await screen.findByRole('feed', { name: 'Messages' });
  await userEvent.click(await within(list).findByRole('button', { name: '1 reply' }));
  return within(await screen.findByRole('region', { name: 'Thread' }));
}

/** Makes the reader ask for reduced motion until the test ends. */
export function askForReducedMotion() {
  matchOnly('(prefers-reduced-motion: reduce)');
}

/** Opens a message's "…" menu. */
export async function openMessageMenu(item: HTMLElement) {
  await userEvent.click(within(item).getByRole('button', { name: 'More actions' }));
  return screen.findByRole('menu');
}

/** Chooses an action in a message's "…" menu. */
export async function chooseMessageAction(item: HTMLElement, action: string) {
  const menu = await openMessageMenu(item);
  await userEvent.click(within(menu).getByRole('menuitem', { name: action }));
}

/** Whether a message's "…" menu offers an action; closes it again. */
export async function offersMessageAction(item: HTMLElement, action: string) {
  const menu = await openMessageMenu(item);
  const found = within(menu).queryByRole('menuitem', { name: action }) !== null;
  // Its trigger closes it; an Escape would also close a thread around it.
  await userEvent.click(within(item).getByRole('button', { name: 'More actions' }));
  expect(screen.queryByRole('menu')).toBeNull();
  return found;
}

/** Chooses an item of a conversation's menu, which its name in the header
 * opens. */
export async function chooseChannelAction(title: string, action: string | RegExp) {
  await userEvent.click(await screen.findByRole('button', { name: title }));
  const menu = await screen.findByRole('menu');
  await userEvent.click(await within(menu).findByRole('menuitem', { name: action }));
}

/** The text of a message field (an editor) as lines: a paragraph or a
 * line break starts a new one. */
export function fieldText(field: HTMLElement): string {
  return [...field.children]
    .map((block) =>
      [...block.childNodes]
        .map((n) =>
          n.nodeName === 'BR' && !(n as Element).classList.contains('ProseMirror-trailingBreak')
            ? '\n'
            : n.textContent,
        )
        .join(''),
    )
    .join('\n');
}
