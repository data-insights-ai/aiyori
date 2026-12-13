// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from '../../realtime/contract';
import { emojiKey } from './customEmoji';

/** The workspace's custom emoji changed. Undefined for other events. */
export const emojiEventKeys = (event: RealtimeEvent): QueryKey[] | undefined =>
  event.type === 'emoji.changed' ? [emojiKey] : undefined;
