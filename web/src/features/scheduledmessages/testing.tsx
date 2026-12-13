// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Test helpers for the later lists (drafts, scheduled messages,
// reminders) on the mocks (mocks/laterState.ts), signed in as Ada: a
// draft in #design, a scheduled message to #general, a failed one to
// #random, a due reminder and one for later. A test renders them beside
// the chat's: renderChat(path, [...chatPages, ...laterPages], LaterLayout).
import { Outlet } from '@tanstack/react-router';
import { screen } from '@testing-library/react';

import { mockAccounts } from '../identity/mocks/identity';
import { SignedInTopics } from '../../realtime/useTopic';
import { NotifyAlerts } from '../notify/inbox/ShellParts';
import { DraftsPage } from '../drafts/DraftsPage';
import { RemindersPage } from '../reminders/RemindersPage';
import { ScheduledPage } from './ScheduledPage';

/** The later pages at their paths. */
export const laterPages = [
  { path: '/drafts', component: DraftsPage },
  { path: '/scheduled', component: ScheduledPage },
  { path: '/reminders', component: RemindersPage },
];

/** The person's realtime topics and alerts, as the signed-in frame has them. */
export function LaterLayout() {
  return (
    <>
      <SignedInTopics me={mockAccounts()[0]?.id ?? ''} />
      <Outlet />
      <NotifyAlerts me={mockAccounts()[0]?.id ?? ''} />
    </>
  );
}

/** The composer of the conversation shown. */
export const composer = () => screen.findByRole('textbox', { name: /^Message #/ });
