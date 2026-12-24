// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Memory in the app: a conversation's record (not for an end-to-end
// encrypted one), what automation wrote into it under each message, and
// its events.
import { lazyRouteComponent } from '@tanstack/react-router';

import type { FeatureManifest } from '../slots';
import { isEntriesParams } from './live/entriesParams';
import { memoryEventKeys } from './realtime';

export const memory = {
  channelTabs: [
    {
      id: 'record',
      label: 'chat.details.record',
      shown: (channel) => !channel.encrypted,
      guests: true,
      Tab: lazyRouteComponent(() => import('./ChannelRecord'), 'ChannelRecordTab'),
    },
  ],
  // What automation wrote into the record from a message, under it.
  messageParts: [
    {
      place: 'extras',
      Part: lazyRouteComponent(() => import('./MessageEntries'), 'MessageEntries'),
    },
  ],
  // The entries assistants propose, in Waiting for you.
  proposals: [
    {
      kind: 'recordEntry',
      Part: lazyRouteComponent(() => import('./RecordEntryItem'), 'RecordEntryItem'),
    },
  ],
  // Entries of a record in a document.
  liveBlocks: [
    {
      kind: 'entries',
      label: 'memory.live.name',
      accepts: isEntriesParams,
      Block: lazyRouteComponent(() => import('./live'), 'EntriesBlock'),
      Settings: lazyRouteComponent(() => import('./live'), 'EntriesSettings'),
    },
  ],
  realtime: { keys: memoryEventKeys },
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;
