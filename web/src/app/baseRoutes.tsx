// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The frame's routes, which features hang their pages on (their manifests).
import type { QueryClient } from '@tanstack/react-query';
import {
  Outlet,
  createRootRouteWithContext,
  createRoute,
  lazyRouteComponent,
  redirect,
} from '@tanstack/react-router';

import { loadMarkdown } from '../features/chat/markdown';
import { RequireSignedIn } from '../features/identity/signin';
import { preloadSlots } from '../features/slots';
import { SignedInTopics } from '../realtime/useTopic';
import { TopBarSlot } from '../ui/page/TopBar';
import { opensAdministration } from './shell/administers';
import { OfflineShell, Shell } from './shell/Shell';

/** The root of the routes, with the app's data cache in its context. */
export const rootRoute = createRootRouteWithContext<{ queryClient: QueryClient }>()({
  component: Outlet,
});

/** Pages for signed-in people share the shell; sign-in and join stand alone.
 * The parts features add to pages load before the first of them shows,
 * the texts beyond sign-in's once someone is signed in (RequireSignedIn). The
 * Markdown renderer starts loading beside them without holding the page:
 * a message that swaps its plain text for the rendered one changes height
 * under a finger about to tap below it. */
declare module '@tanstack/react-router' {
  interface StaticDataRouteOption {
    /** The page is a view that scrolls itself (a conversation): it fills
     * the window below the bar and never scrolls (AppShellContent fill). */
    fillsPage?: boolean;
  }
}

export const signedInRoute = createRoute({
  getParentRoute: () => rootRoute,
  id: 'signed-in',
  loader: () => {
    // A failure here is not the page's: the first message to show tries
    // again.
    loadMarkdown().catch(() => undefined);
    return preloadSlots();
  },
  component: () => (
    <RequireSignedIn offline={<OfflineShell />}>
      {(me) => (
        <>
          {/* Outside the shell, which on a phone's start screen shows its own
              list instead of the page: the person's topics stay followed
              there too. */}
          <SignedInTopics me={me.id} guest={me.role === 'guest'} />
          <Shell me={me}>
            <TopBarSlot>
              <Outlet />
            </TopBarSlot>
          </Shell>
        </>
      )}
    </RequireSignedIn>
  ),
});

// The settings and the administration: a page of sections each, every
// section its own route (a feature's manifest), so it loads alone and a
// link or Back reaches it. The page's own address shows the navigation
// alone on a narrow page and the first section beside it on a wide one.

/** /settings, the parent of the settings' sections. */
export const settingsRoute = createRoute({
  getParentRoute: () => signedInRoute,
  path: '/settings',
  component: lazyRouteComponent(() => import('./shell/sectionPages'), 'SettingsLayout'),
});

/** /you, the person's own page: the phone's "You" tab. */
export const youRoute = createRoute({
  getParentRoute: () => signedInRoute,
  path: '/you',
  component: lazyRouteComponent(() => import('./phone/YouPage'), 'YouPage'),
});

/** /admin, the parent of the administration's sections. */
export const adminRoute = createRoute({
  getParentRoute: () => signedInRoute,
  path: '/admin',
  // The sidebar hides the administration from members; an address typed in
  // goes to the settings.
  beforeLoad: async ({ context }) => {
    if ((await opensAdministration(context.queryClient)) === false)
      // eslint-disable-next-line @typescript-eslint/only-throw-error -- the router's redirect is thrown
      throw redirect({ to: '/settings', replace: true });
  },
  component: lazyRouteComponent(() => import('./shell/sectionPages'), 'AdminLayout'),
});

/** Every address without a page of its own, also below /settings and
 * /admin: in the frame, as the installed app has no address bar to leave by. */
export const notFoundRoute = createRoute({
  getParentRoute: () => signedInRoute,
  path: '$',
  component: lazyRouteComponent(() => import('./shell/NotFoundPage'), 'NotFoundPage'),
});

/** An address a page moved from, which leads to where it is now (a
 * bookmark, a link in a mail or the handbook of an older release). */
export function movedRoute(from: string, to: NonNullable<Parameters<typeof redirect>[0]['to']>) {
  return createRoute({
    getParentRoute: () => signedInRoute,
    path: from,
    beforeLoad: () => {
      // eslint-disable-next-line @typescript-eslint/only-throw-error -- the router's redirect is thrown
      throw redirect({ to, replace: true });
    },
  });
}
