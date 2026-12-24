// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from '../../realtime/contract';
import { workspaceSearchKey } from './queries';

const changes: readonly string[] = ['message.deleted', 'messages.expired', 'messages.imported'];

/** Messages taken away, or imported, change the searches documents show;
 * undefined for other events. */
export function searchEventKeys(event: RealtimeEvent): QueryKey[] | undefined {
  return changes.includes(event.type) ? [workspaceSearchKey] : undefined;
}
