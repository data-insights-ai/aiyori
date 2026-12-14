// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from '../../realtime/contract';
import { scanningKeys } from './queries';

/** An admin changed whether and how uploads are scanned. Undefined for
 * other events. */
export const scanningEventKeys = (event: RealtimeEvent): QueryKey[] | undefined =>
  event.type === 'scanning.changed' ? [scanningKeys.settings] : undefined;
