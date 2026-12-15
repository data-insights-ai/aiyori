// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from '../../realtime/contract';
import { workflowKeys } from './queries';

/** A channel's workflow was created, changed, enabled, paused or deleted,
 * or one of its runs started, moved on or ended. Undefined for other
 * events. */
export const workflowEventKeys = (event: RealtimeEvent): QueryKey[] | undefined => {
  if (event.type === 'workflow_run.changed') {
    return [
      event.workflowId ? workflowKeys.runs(event.workflowId) : workflowKeys.allRuns,
      event.runId ? workflowKeys.run(event.runId) : workflowKeys.anyRun,
    ];
  }
  if (event.type !== 'workflow.changed') return undefined;
  if (!event.channelId) return [workflowKeys.all];
  const keys: QueryKey[] = [workflowKeys.channel(event.channelId)];
  if (event.workflowId) keys.push(workflowKeys.workflow(event.workflowId));
  return keys;
};
