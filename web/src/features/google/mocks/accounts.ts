// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { mockGoogleAccounts } from '../../connectors/mocks/connectors';

/** The caller's Google account a call goes to, as on the server: the one
 * the request names (its query, or named for a body), else the first that
 * lets Aiyori use the access; undefined when none does. */
export function accountWith(access: string, url: string, named?: string): string | undefined {
  const account = named ?? new URL(url).searchParams.get('account');
  return mockGoogleAccounts().find(
    (c) => c.accesses.includes(access) && (account === null || c.account === account),
  )?.account;
}

/** Whether the caller connected a Google account at all, which /meet
 * creates calls in. */
export const hasGoogle = () => mockGoogleAccounts().length > 0;
