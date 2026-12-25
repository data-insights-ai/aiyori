// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from '../../realtime/contract';
import { workflowKeys } from './queries';

/** What a changed workflow makes stale. */
const changedKeys = (event: RealtimeEvent): QueryKey[] => {
  // Told on the person's topic alone, without a channel: a workflow of
  // their own, or one proposed to them, which a channel's list may hold.
  if (!event.channelId)
    return event.workflowId
      ? [workflowKeys.own, workflowKeys.channels, workflowKeys.workflow(event.workflowId)]
      : [workflowKeys.all];
  if (!event.workflowId) {
    return [workflowKeys.channel(event.channelId), workflowKeys.limits(event.channelId)];
  }
  return [
    workflowKeys.channel(event.channelId),
    workflowKeys.workflow(event.workflowId),
    workflowKeys.digest(event.channelId),
  ];
};

/** A channel's workflow (or the caller's own, without channelId) was
 * created, changed, enabled, paused or deleted,
 * or its own limits changed (no workflowId), or one of its runs started,
 * moved on or ended; or, for an admin, a workflow of the workspace
 * changed (no ids: the overview refetches); or a channel's labels
 * changed, which bring its workspace workflows; or a slash command came
 * or went, which may take a channel's workflow's command
 * (commandShadowed); or a message was deleted or edited, with the digest
 * written from it; or events were missed. Undefined for other events. */
export const workflowEventKeys = (event: RealtimeEvent): QueryKey[] | undefined => {
  if (event.type === 'resync') return [workflowKeys.all];
  if (event.type === 'workflow_overview.changed') return [workflowKeys.overview];
  // The event names no channel: every list and open workflow refetches.
  if (event.type === 'commands.changed') return [workflowKeys.channels, workflowKeys.anyWorkflow];
  if ((event.type === 'message.deleted' || event.type === 'message.edited') && event.channelId)
    return [workflowKeys.digest(event.channelId)];
  // A label on or off the channel brings or takes its workspace workflows.
  if (event.type === 'channel_labels.changed' && event.channelId)
    return [workflowKeys.channel(event.channelId)];
  if (event.type === 'workflow_run.changed') {
    return [
      event.workflowId ? workflowKeys.runs(event.workflowId) : workflowKeys.allRuns,
      event.runId ? workflowKeys.run(event.runId) : workflowKeys.anyRun,
      event.channelId ? workflowKeys.digest(event.channelId) : workflowKeys.digests,
    ];
  }
  return event.type === 'workflow.changed' ? changedKeys(event) : undefined;
};
