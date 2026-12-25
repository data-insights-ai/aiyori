// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from '../../realtime/contract';
import { dataSetKeys } from './queries';

/** A conversation's list of data sets and the one that changed with its
 * rows, on the conversation's topic. Once nobody follows a conversation,
 * every data set is stale: their keys do not say whose they are; so is all
 * once events were missed. Undefined for other events. */
export function dataSetEventKeys(event: RealtimeEvent): QueryKey[] | undefined {
  if (event.type === 'resync') return [dataSetKeys.all];
  if (!event.channelId) return undefined;
  if (event.type === 'channel.stale') return [dataSetKeys.list(event.channelId), dataSetKeys.each];
  if (event.type !== 'data_set.changed' || !event.dataSetId) return undefined;
  return [dataSetKeys.list(event.channelId), dataSetKeys.one(event.dataSetId)];
}
