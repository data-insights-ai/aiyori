// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryClient } from '@tanstack/react-query';

import type { components } from '../../api/schema.gen';
import { meQuery } from '../../features/identity';

type Role = components['schemas']['User']['role'];

/** Whether a role opens the administration: an admin's, and a compliance
 * account's sections of it (legal holds). */
export const administers = (role: Role | undefined) => role === 'admin' || role === 'compliance';

/** Whether the signed-in person opens the administration. A cached role
 * that does is believed (the server checks every call); anything else is
 * asked once more, so someone just made an admin gets in. Undefined when
 * the request fails, which RequireSignedIn shows. */
export async function opensAdministration(queryClient: QueryClient): Promise<boolean | undefined> {
  if (administers(queryClient.getQueryData(meQuery.queryKey)?.role)) return true;
  try {
    const me = await queryClient.query({ ...meQuery, staleTime: 0 });
    return administers(me?.role);
  } catch {
    return undefined;
  }
}
