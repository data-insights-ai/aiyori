// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  SidebarGroup,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
} from '@data-insights-ai/ui';
import { Link, useRouterState } from '@tanstack/react-router';
import { MessageCircleMore } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { useUnreadThreads } from './followedThreads';

/** The sidebar's way to the followed threads, with how many have new replies. */
export function ThreadsNav() {
  const { t } = useTranslation();
  const unread = useUnreadThreads();
  const path = useRouterState({ select: (s) => s.location.pathname });
  return (
    <SidebarGroup>
      <SidebarMenu>
        <SidebarMenuItem>
          <SidebarMenuButton
            label={t('threads.title')}
            active={path === '/threads'}
            {...(unread > 0
              ? {
                  badge: String(unread),
                  badgeTone: 'alert' as const,
                  'aria-describedby': 'threads-unread',
                }
              : {})}
            render={<Link to="/threads" />}
          >
            <MessageCircleMore />
          </SidebarMenuButton>
          {unread > 0 && (
            <span hidden id="threads-unread">
              {t('threads.unread', { count: unread })}
            </span>
          )}
        </SidebarMenuItem>
      </SidebarMenu>
    </SidebarGroup>
  );
}
