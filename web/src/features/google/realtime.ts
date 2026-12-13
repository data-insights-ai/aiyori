// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from '../../realtime/contract';
import { googleKeys } from './googleQueries';

/** What the caller reads at Google: the organization's Google app (the
 * catalog entry's) and their own Google accounts (Settings → Connectors)
 * decide it. Undefined for other events. */
export function googleEventKeys(event: RealtimeEvent): QueryKey[] | undefined {
  switch (event.type) {
    case 'connector_connection.updated':
    case 'connector_server.updated':
      return [googleKeys.reads];
    default:
      return undefined;
  }
}
