// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Outlet } from '@tanstack/react-router';

import { mockAccounts, resetIdentityMock } from '../identity/mocks/identity';
import { SignedInTopics } from '../../realtime/useTopic';
import { SettingsPage } from './preferences/SettingsPage';
import { InboxPage } from './inbox/InboxPage';
import { AppBadge, NotifyAlerts, NotifyBarItems } from './inbox/ShellParts';
import { useActivityCount } from './inbox/inboxItems';

/** What the phone's Activity tab counts. */
function ActivityBadge({ me }: { me: string }) {
  return <p>Activity badge: {useActivityCount(me)}</p>;
}

/** The inbox at / and the notification settings, for renderChat. */
export const inboxPages = [
  { path: '/', component: InboxPage },
  { path: '/settings/notifications', component: SettingsPage },
];

/** Signs Ada in; the frame around the pages, with the bell and the alerts. */
export function inboxFrame() {
  resetIdentityMock(true);
  const ada = mockAccounts()[0];
  if (!ada) throw new Error('no mock account');
  return () => (
    <>
      <NotifyBarItems me={ada.id} />
      <ActivityBadge me={ada.id} />
      <SignedInTopics me={ada.id} />
      <Outlet />
      <NotifyAlerts me={ada.id} />
      <AppBadge me={ada.id} />
    </>
  );
}
