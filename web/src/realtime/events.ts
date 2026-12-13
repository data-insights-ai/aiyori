// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type QueryKey, hashKey } from '@tanstack/react-query';

import { installedFeatures } from '../features/slots';
import type { RealtimeEvent } from './contract';

/** The queries an event makes stale, as every feature that shows its
 * state names them (its manifest's realtime): a renamed account is the
 * directory's, the administration's and the assistants' list. The event's
 * data never goes into the cache: the refetch goes through the API, which
 * checks what one may see. */
export function keysFor(event: RealtimeEvent): QueryKey[] {
  const keys = installedFeatures().flatMap((feature) => feature.realtime?.keys(event) ?? []);
  // Two features may name the same query; it refetches once.
  return [...new Map(keys.map((key) => [hashKey(key), key])).values()];
}
