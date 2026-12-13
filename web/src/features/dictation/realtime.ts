// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from '../../realtime/contract';
import { dictationKeys } from './queries';

/** An admin changed how dictation works; every composer follows. Undefined
 * for other events. */
export const dictationEventKeys = (event: RealtimeEvent): QueryKey[] | undefined =>
  event.type === 'dictation.changed' ? [dictationKeys.settings] : undefined;
