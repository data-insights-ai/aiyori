// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from '../../realtime/contract';
import { workflowKeys } from './queries';

/** A channel's workflow was created, changed, enabled, paused or deleted.
 * Undefined for other events. */
export const workflowEventKeys = (event: RealtimeEvent): QueryKey[] | undefined => {
  if (event.type !== 'workflow.changed') return undefined;
  if (!event.channelId) return [workflowKeys.all];
  const keys: QueryKey[] = [workflowKeys.channel(event.channelId)];
  if (event.workflowId) keys.push(workflowKeys.workflow(event.workflowId));
  return keys;
};
