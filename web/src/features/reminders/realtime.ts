// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from '../../realtime/contract';
import { scheduleKeys } from '../scheduledmessages';

/** The person's reminders, on their user topic, changed or due; the
 * summary counts the due ones, so either refreshes it too. Undefined for
 * other events. */
export const reminderEventKeys = (event: RealtimeEvent): QueryKey[] | undefined =>
  event.type === 'reminders.changed' || event.type === 'reminder.due'
    ? [scheduleKeys.reminders, scheduleKeys.summary]
    : undefined;
