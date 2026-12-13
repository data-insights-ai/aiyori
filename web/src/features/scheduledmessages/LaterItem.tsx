// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { SidebarMenuButton, SidebarMenuItem } from '@data-insights-ai/ui';
import { Link, useRouterState } from '@tanstack/react-router';
import type { ReactNode } from 'react';

/** One entry of the sidebar's things for later, beside the saved
 * messages at its top: drafts, scheduled messages and reminders each add
 * theirs through the sidebar slot. The badge's words are its description,
 * so the visible name stays the accessible one (WCAG 2.5.3), as for unread
 * counts. */
export function LaterItem({
  to,
  label,
  count,
  alert = false,
  words,
  children,
}: {
  to: '/drafts' | '/scheduled' | '/reminders';
  label: string;
  count: number;
  alert?: boolean;
  words: string;
  children: ReactNode;
}) {
  const path = useRouterState({ select: (s) => s.location.pathname });
  const described = `later-${to.slice(1)}`;
  return (
    <SidebarMenuItem>
      <SidebarMenuButton
        label={label}
        active={path === to}
        render={<Link to={to} />}
        {...(count > 0
          ? {
              badge: String(count),
              badgeTone: alert ? ('alert' as const) : ('neutral' as const),
              'aria-describedby': described,
            }
          : {})}
      >
        {children}
      </SidebarMenuButton>
      {count > 0 && (
        <span hidden id={described}>
          {words}
        </span>
      )}
    </SidebarMenuItem>
  );
}
