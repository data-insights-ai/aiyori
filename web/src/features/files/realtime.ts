// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from '../../realtime/contract';
import { attachmentKeys } from './queries';

/** The malware scanner is done with a file: its record refetches, which
 * an upload waiting in the composer reads (a message's files refetch with
 * the message, chat/realtime.ts). Undefined for other events. */
export const filesEventKeys = (event: RealtimeEvent): QueryKey[] | undefined =>
  event.type === 'attachment.scanned' && event.attachmentId
    ? [attachmentKeys.one(event.attachmentId)]
    : undefined;
