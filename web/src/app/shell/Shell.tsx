// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  AppShellBar,
  AppShellBarEnd,
  AppShellContent,
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarHeader,
  SidebarInset,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarProvider,
  SidebarTrigger,
  useKeyboardInset,
} from '@data-insights-ai/ui';
import { Link, useMatches, useRouterState } from '@tanstack/react-router';
import { CircleQuestionMark, MessagesSquare, Settings2, ShieldCheck } from 'lucide-react';
import { type ReactNode, useId } from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../api/schema.gen';
import { ShortcutsHelp } from '../../features/chat/actions';
import { ConversationNav } from '../../features/chat/sidebar';
import { ForgetDeviceDialog } from '../../features/identity';
import { NotifyAlerts, NotifyBarItems } from '../../features/notify/inbox';
import { SearchBox } from '../../features/search';
import { useWorkspace } from '../../features/workspace';
import { WorkspaceLogo } from '../../features/workspace/settings';
import { OfflineNotice, OfflineStatus } from '../../worker/WorkerNotices';
import { RealtimeNotice } from '../../realtime/RealtimeNotice';
import { administers } from './administers';
import { AccountMenu } from './AccountMenu';
import { AppVersion, UpdateRailItem } from '../release/AppVersion';
import { ServerRelease } from '../release/ServerRelease';
import { usePhoneLayout } from '../../ui/media';
import { PartBoundary } from '../../ui/PartBoundary';
import { BackgroundParts, Notices } from './slotParts';
import { useFocusOnPage } from './pageFocus';
import { docsStart } from '../help';
import { PhoneShell } from '../phone/PhoneShell';

type User = components['schemas']['User'];

/** The frame of every signed-in page: the sidebar with the workspace, the
 * conversations and the settings, the bar with the page's name, the page. */
export function Shell({ me, children }: { me: User; children: ReactNode }) {
  // A phone gets an app of its own build: no drawer, a tab bar (PhoneShell).
  const phone = usePhoneLayout();
  return (
    <>
      {phone ? (
        <PhoneShell me={me}>{children}</PhoneShell>
      ) : (
        <DeskShell me={me}>{children}</DeskShell>
      )}
      <PartBoundary>
        <ShortcutsHelp />
      </PartBoundary>
      <PartBoundary quiet>
        <ServerRelease />
      </PartBoundary>
    </>
  );
}

/** The frame at a desk: the sidebar, the bar, the page. */
function DeskShell({ me, children }: { me: User; children: ReactNode }) {
  const { t } = useTranslation();
  const workspace = useWorkspace();
  // The design system's AppShellContent is the page's <main id="di-content">.
  useFocusOnPage('di-content');
  return (
    <Frame
      name={workspace.data?.name ?? t('app.name')}
      logo={
        workspace.data?.logoUpdatedAt ? (
          <WorkspaceLogo workspace={workspace.data} className="workspace-logo" />
        ) : undefined
      }
      nav={
        <PartBoundary>
          <ConversationNav me={me.id} />
        </PartBoundary>
      }
      footer={
        <>
          <PartBoundary>
            <Settings me={me} />
          </PartBoundary>
          <PartBoundary>
            <AppVersion className="app-version" />
          </PartBoundary>
        </>
      }
      bar={
        <>
          <PartBoundary>
            <SearchBox />
          </PartBoundary>
          <AppShellBarEnd moreLabel={t('navigation.more')}>
            {/* A bar item has no room for the fallback; the inbox, the
                start page, says it. */}
            <PartBoundary quiet>
              <NotifyBarItems me={me.id} />
            </PartBoundary>
          </AppShellBarEnd>
        </>
      }
      after={
        <PartBoundary>
          <NotifyAlerts me={me.id} />
        </PartBoundary>
      }
    >
      <OfflineStatus />
      <RealtimeNotice />
      <Notices />
      <BackgroundParts />
      <ForgetDeviceDialog />
      {children}
    </Frame>
  );
}

/** The frame of a start without a connection: the app's name, the
 * drawer with the documentation, and the offline notice. It shows nothing
 * of the person or the workspace, which the device does not keep. */
export function OfflineShell() {
  const { t } = useTranslation();
  return (
    <Frame
      name={t('app.name')}
      nav={null}
      footer={
        <SidebarMenu>
          <HelpLink />
        </SidebarMenu>
      }
    >
      <OfflineNotice />
    </Frame>
  );
}

function Frame({
  name,
  logo,
  nav,
  footer,
  bar,
  after,
  children,
}: {
  name: string;
  logo?: ReactNode;
  nav: ReactNode;
  footer: ReactNode;
  bar?: ReactNode;
  after?: ReactNode;
  children: ReactNode;
}) {
  const { t } = useTranslation();
  const fills = useMatches({ select: (matches) => matches.some((m) => m.staticData.fillsPage) });
  useKeyboardInset();
  return (
    <SidebarProvider skipLabel={t('navigation.skip')}>
      <Sidebar label={t('navigation.label')} closeLabel={t('navigation.close')}>
        <SidebarHeader>
          <SidebarMenu>
            <SidebarMenuItem>
              <SidebarMenuButton label={name} render={<Link to="/" />}>
                {logo ?? <MessagesSquare />}
              </SidebarMenuButton>
            </SidebarMenuItem>
          </SidebarMenu>
        </SidebarHeader>
        <SidebarContent>{nav}</SidebarContent>
        <SidebarFooter>{footer}</SidebarFooter>
      </Sidebar>
      <SidebarInset>
        <AppShellBar>
          <SidebarTrigger label={t('navigation.toggle')} />
          {bar}
        </AppShellBar>
        <AppShellContent height={fills ? 'fill' : 'auto'}>{children}</AppShellContent>
        {after}
      </SidebarInset>
    </SidebarProvider>
  );
}

/** The person's own menu (status, theme, signing out), the settings, for
 * admins and compliance accounts the administration, and the documentation,
 * with the running release under it (AppVersion); on the rail, where that
 * is hidden, a waiting version's reload (UpdateRailItem). The settings and
 * the administration are pages of sections (`sectionPages.tsx`). */
function Settings({ me }: { me: User }) {
  const { t } = useTranslation();
  return (
    <SidebarMenu>
      <AccountMenu me={me} />
      <PageLink to="/settings" label={t('navigation.settings')} icon={<Settings2 />} />
      {administers(me.role) && (
        <PageLink to="/admin" label={t('navigation.admin')} icon={<ShieldCheck />} />
      )}
      <HelpLink />
      <UpdateRailItem />
    </SidebarMenu>
  );
}

/** A page of tabs in the sidebar's lower menu, marked while any of its
 * tabs is open. */
function PageLink({
  to,
  label,
  icon,
}: {
  to: '/settings' | '/admin';
  label: string;
  icon: ReactNode;
}) {
  const path = useRouterState({ select: (s) => s.location.pathname });
  const open = path === to || path.startsWith(`${to}/`);
  return (
    <SidebarMenuItem>
      <SidebarMenuButton label={label} active={open} render={<Link to={to} />}>
        {icon}
      </SidebarMenuButton>
    </SidebarMenuItem>
  );
}

/** The documentation, which opens in a new tab (help.ts); the link says
 * so in its description. */
function HelpLink() {
  const { t } = useTranslation();
  const newTab = useId();
  return (
    <SidebarMenuItem>
      <SidebarMenuButton
        label={t('navigation.help')}
        aria-describedby={newTab}
        render={<a href={docsStart} target="_blank" rel="noopener" />}
      >
        <CircleQuestionMark />
      </SidebarMenuButton>
      <span hidden id={newTab}>
        {t('navigation.newTab')}
      </span>
    </SidebarMenuItem>
  );
}
