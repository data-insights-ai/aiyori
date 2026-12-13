// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from '../../realtime/contract';
import { holdsKeys } from './queries';

/** A changed hold, or one of its exports, refetches the holds, their
 * exports and the settings; the event names the hold only. Undefined for
 * other events. */
export function holdsRealtimeKeys(event: RealtimeEvent): QueryKey[] | undefined {
  return event.type === 'hold.updated' ? [holdsKeys.all] : undefined;
}
