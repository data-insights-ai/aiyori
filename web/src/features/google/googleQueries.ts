// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryClient } from '@tanstack/react-query';

import {
  type ConnectorConnection,
  fetchBuiltinAccounts,
  useBuiltinConnector,
  useConnectBuiltin,
  useInstallationApp,
} from '../connectors';
import { integrationKeys } from '../integrations';

/** Google's name in the connectors' catalog, a built-in connector
 * (migration 00003 of the connectors module). */
export const googleConnector = 'google';

// Under the integrations' keys, so a resync after a reconnect refetches
// them with those; the feature's realtime.ts makes them stale.
export const googleKeys = {
  // What the person reads at Google (Drive, mail): their accounts'
  // accesses and the organization's Google app.
  reads: [...integrationKeys.all, 'google-reads'] as const,
};

/** Google as the catalog has it, and the caller's accounts there. */
export const useGoogle = () => useBuiltinConnector(googleConnector);

/** The caller's Google accounts; none while loading. */
export function useGoogleAccounts(): ConnectorConnection[] {
  return useGoogle().accounts ?? [];
}

/** The caller's Google accounts as the server has them now. */
export const fetchGoogleAccounts = (queries: QueryClient) =>
  fetchBuiltinAccounts(queries, googleConnector);

/** Leaves for Google to connect an account or add accesses to one. */
export const useConnectGoogle = () => useConnectBuiltin(googleConnector);

/** The installation's Google OAuth client, for an admin. */
export const useGoogleClient = () => useInstallationApp(googleConnector);

/** Whether the caller connected a Google account whose calendar their
 * assistant may read while it drafts for them (draft help's "Ask your
 * calendar"). */
export function useHasCalendar(): boolean {
  return useGoogleAccounts().some((c) => c.accesses.includes('calendar'));
}
