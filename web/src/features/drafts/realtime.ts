// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from '../../realtime/contract';
import { scheduleKeys } from '../scheduledmessages';

/** The person's drafts, on their user topic; the summary counts them, so a
 * change refreshes it too. Undefined for other events. */
export const draftEventKeys = (event: RealtimeEvent): QueryKey[] | undefined =>
  event.type === 'drafts.changed' ? [scheduleKeys.drafts, scheduleKeys.summary] : undefined;
