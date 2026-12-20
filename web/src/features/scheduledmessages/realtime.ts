// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from '../../realtime/contract';
import { scheduleKeys } from './queries';

/** The person's scheduled messages, which the summary counts, so a change
 * refreshes it too, on their user topic. A resync refetches all the
 * later lists (drafts, reminders and the assistants' tasks share these
 * keys). Undefined for other events. */
export function scheduledEventKeys(event: RealtimeEvent): QueryKey[] | undefined {
  if (event.type === 'scheduled-messages.changed')
    return [scheduleKeys.scheduled, scheduleKeys.summary];
  return event.type === 'resync' ? [scheduleKeys.all] : undefined;
}
