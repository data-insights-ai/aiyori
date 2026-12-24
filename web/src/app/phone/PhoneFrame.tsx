// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Link, useRouterState } from '@tanstack/react-router';
import { Bell, CircleUserRound, MessagesSquare } from 'lucide-react';
import { type ReactNode, useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';

import { useActivityCount } from '../../features/notify/inbox';
import { PartBoundary } from '../../ui/PartBoundary';
import { ScreenMeasurements } from '../measurements/ScreenMeasurements';
import { pageId } from '../shell/pageFocus';
import { useSwipeBack } from './swipeBack';

/*
 * What the frame of the signed-in pages (shell/Shell.tsx) has on a phone,
 * as the phone chat apps are built: no drawer and no bar. The start screen
 * is the conversation list (PhoneHome); a conversation fills the screen;
 * the tab bar at the bottom reaches the activity (the inbox) and the
 * person's own page (YouPage) from every other screen.
 */

/** A conversation, its details or a message: a screen of its own, full
 * height, left by its back arrow or a swipe, without the tab bar. */
const conversation = /^\/(channels|direct|messages)\/[^/]+/;

/** Whether the screen is a conversation's or one with the tab bar. */
export function usePhoneScreen(): 'conversation' | 'tab' {
  return useRouterState({
    select: (s) => (conversation.test(s.location.pathname) ? 'conversation' : 'tab'),
  });
}

/** How a phone moves between its screens: a swipe back and the focus; and
 * its measurements over them. Mounted only on a phone. */
export function PhoneScreens() {
  useSwipeBack();
  useFocusOnScreen();
  return (
    <PartBoundary>
      <ScreenMeasurements />
    </PartBoundary>
  );
}

/** Each screen replaces the one before, and with it the link or button
 * that had the focus: the focus moves to the new screen, its heading
 * where it takes the focus, else its main, without scrolling (WCAG 2.4.3);
 * back on the list, the conversation one came from. A screen that places
 * the focus itself (a thread, a dialog) keeps it. */
function useFocusOnScreen() {
  const path = useRouterState({ select: (s) => s.location.pathname });
  const previous = useRef<string | undefined>(undefined);
  useEffect(() => {
    const from = previous.current;
    previous.current = path;
    if (from === undefined) return;
    const frame = requestAnimationFrame(() => {
      // The screen before left the focus on main or nowhere; elsewhere a
      // screen placed it itself.
      const main = document.getElementById(pageId);
      const active = document.activeElement;
      if (active && active !== document.body && active !== main && active.isConnected) return;
      const links = path === '/' && main ? [...main.querySelectorAll<HTMLElement>('a[href]')] : [];
      const to =
        links.find((a) => a.getAttribute('href') === from) ??
        main?.querySelector<HTMLElement>('h1[tabindex]') ??
        main;
      to?.focus({ preventScroll: true });
    });
    return () => {
      cancelAnimationFrame(frame);
    };
  }, [path]);
}

/** The tab bar: the conversations, Activity with the count of what it
 * lists, and the person's own page. The count reads the inbox, a feature of
 * its own: it stands in quiet boundaries, so the tabs outlive it. A
 * conversation has the whole screen, without it. */
export function PhoneTabs({ me }: { me: string }) {
  const { t } = useTranslation();
  const path = useRouterState({ select: (s) => s.location.pathname });
  const screen = usePhoneScreen();
  if (screen === 'conversation') return null;
  const tab = (
    to: '/' | '/activity' | '/you',
    label: string,
    icon: ReactNode,
    count?: (shown: (n: number) => ReactNode) => ReactNode,
  ) => {
    const current = to === '/' ? path === '/' : path.startsWith(to);
    return (
      <Link to={to} className="phone-tab" aria-current={current ? 'page' : undefined}>
        <span className="phone-tab-icon" aria-hidden>
          {icon}
          {count?.((n) => (
            <span className="phone-tab-badge">{n > 99 ? '99+' : n}</span>
          ))}
        </span>
        <span>{label}</span>
        {count?.((n) => (
          <span className="visually-hidden">{t('navigation.activityCount', { count: n })}</span>
        ))}
      </Link>
    );
  };
  const activity = (shown: (n: number) => ReactNode) => (
    <PartBoundary quiet>
      <ActivityCount me={me} shown={shown} />
    </PartBoundary>
  );
  return (
    <nav className="phone-tabs" aria-label={t('navigation.tabs')}>
      {tab('/', t('navigation.chatsTab'), <MessagesSquare />)}
      {tab('/activity', t('navigation.activity'), <Bell />, activity)}
      {tab('/you', t('navigation.you'), <CircleUserRound />)}
    </nav>
  );
}

/** What the inbox counts, shown while there is any. */
function ActivityCount({ me, shown }: { me: string; shown: (n: number) => ReactNode }) {
  const waiting = useActivityCount(me);
  return waiting > 0 ? shown(waiting) : null;
}
