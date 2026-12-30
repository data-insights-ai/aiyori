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
  useSidebar,
} from '@data-insights-ai/ui';
import { Link, useMatches, useRouterState } from '@tanstack/react-router';
import { CircleQuestionMark, MessagesSquare, Settings2, ShieldCheck } from 'lucide-react';
import { Fragment, type ReactNode, useEffect, useId } from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../api/schema.gen';
import { ShortcutsHelp } from '../../features/chat/actions';
import { ConversationNav } from '../../features/chat/sidebar';
import { ForgetDeviceDialog } from '../../features/identity';
import { AppBadge, NotifyAlerts, NotifyBarItems } from '../../features/notify/inbox';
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
import { HeldDialogs } from '../../ui/page/heldDialog';
import { BackgroundParts, Notices } from './slotParts';
import { useKeptScroll } from './keptScroll';
import { useFocusOnPage } from './pageFocus';
import { docsStart } from '../help';
import { PhoneScreens, PhoneTabs, usePhoneScreen } from '../phone/PhoneFrame';
import { PhoneHome } from '../phone/PhoneHome';

type User = components['schemas']['User'];

/**
 * The frame of every signed-in page. At a desk: the sidebar with the
 * workspace, the conversations and the settings, the bar, the page. On a
 * phone no drawer and no bar but a tab bar, and the conversation list as
 * the start screen, with the notices under its header, never over the list
 * or a conversation.
 *
 * Both are one tree in which the page has one place, so turning a phone
 * changes only what stands around it: the page keeps its dialogs, its
 * fields and the focus. The address "/" alone is another page on each: the
 * conversation list on a phone, the inbox at a desk; what is typed in the
 * list's dialogs stays (HeldDialogs).
 */
export function Shell({ me, children }: { me: User; children: ReactNode }) {
  const phone = usePhoneLayout();
  const start = useRouterState({ select: (s) => s.location.pathname === '/' });
  const notices = (
    <>
      <OfflineStatus />
      <RealtimeNotice />
      <Notices />
    </>
  );
  return (
    <HeldDialogs>
      <Frame
        phone={phone}
        sidebar={<DeskSidebar me={me} />}
        bar={<DeskBar me={me} />}
        after={
          <>
            {phone && <PhoneTabs me={me.id} />}
            <PartBoundary>
              <NotifyAlerts me={me.id} />
            </PartBoundary>
            <PartBoundary quiet>
              <AppBadge me={me.id} />
            </PartBoundary>
            <BackgroundParts />
            <ForgetDeviceDialog />
          </>
        }
      >
        {!phone && notices}
        {phone && start ? (
          <PartBoundary>
            <PhoneHome me={me.id}>{notices}</PhoneHome>
          </PartBoundary>
        ) : (
          children
        )}
      </Frame>
      {phone ? <PhoneScreens /> : <DeskFocus />}
      <PartBoundary>
        <ShortcutsHelp />
      </PartBoundary>
      <PartBoundary quiet>
        <ServerRelease />
      </PartBoundary>
    </HeldDialogs>
  );
}

/** Moves the focus to a page opened at a desk; a phone's screens have
 * their own rule (PhoneScreens). */
function DeskFocus() {
  useFocusOnPage();
  return null;
}

function DeskSidebar({ me }: { me: User }) {
  const { t } = useTranslation();
  const workspace = useWorkspace();
  return (
    <FrameSidebar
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
    />
  );
}

/** What the bar at a desk holds after the sidebar's button. */
function DeskBar({ me }: { me: User }) {
  const { t } = useTranslation();
  return (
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
  );
}

/** The frame of a start without a connection: the app's name, the
 * drawer with the documentation, and the offline notice. It shows nothing
 * of the person or the workspace, which the device does not keep. */
export function OfflineShell() {
  const { t } = useTranslation();
  return (
    <Frame
      sidebar={
        <FrameSidebar
          name={t('app.name')}
          nav={null}
          footer={
            <SidebarMenu>
              <HelpLink />
            </SidebarMenu>
          }
        />
      }
    >
      <OfflineNotice />
    </Frame>
  );
}

/** The design system's frame, the same elements at a desk and on a phone:
 * another one around the page would mount it anew. What does not fit a
 * phone the app's styles undo (styles.css, .phone-app). */
function Frame({
  phone = false,
  sidebar,
  bar,
  after,
  children,
}: {
  phone?: boolean;
  /** The sidebar and what the bar holds, at a desk only. */
  sidebar: ReactNode;
  bar?: ReactNode;
  after?: ReactNode;
  children: ReactNode;
}) {
  const { t } = useTranslation();
  const fills = useMatches({ select: (matches) => matches.some((m) => m.staticData.fillsPage) });
  const screen = usePhoneScreen();
  useKeyboardInset();
  useKeptScroll(phone);
  return (
    <SidebarProvider skipLabel={t('navigation.skip')}>
      {!phone && sidebar}
      <SidebarInset>
        <div className={phone ? 'phone-app' : 'desk-app'} data-screen={phone ? screen : undefined}>
          {!phone && (
            <AppShellBar>
              <SidebarTrigger label={t('navigation.toggle')} />
              {bar}
            </AppShellBar>
          )}
          <AppShellContent height={fills && !phone ? 'fill' : 'auto'}>
            {/* One child: AppShellContent looks through its children. */}
            <Fragment>{children}</Fragment>
          </AppShellContent>
          {after}
        </div>
      </SidebarInset>
    </SidebarProvider>
  );
}

function FrameSidebar({
  name,
  logo,
  nav,
  footer,
}: {
  name: string;
  logo?: ReactNode;
  nav: ReactNode;
  footer: ReactNode;
}) {
  const { t } = useTranslation();
  const { setMobileOpen } = useSidebar();
  // An open drawer goes with the sidebar when a phone is turned upright, and
  // is not open again when it is turned back.
  useEffect(
    () => () => {
      setMobileOpen(false);
    },
    [setMobileOpen],
  );
  return (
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
