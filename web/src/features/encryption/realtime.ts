// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from '../../realtime/contract';
import { encryptionKeys } from './keys';

/** The queries each encryption event makes stale: a channel's group moved
 * on (who is in it, and what this device can open now), a welcome took
 * this device into groups, someone's devices or one's own keys changed.
 * Undefined for other events. */
export const encryptionEventKeys = (event: RealtimeEvent): QueryKey[] | undefined => {
  switch (event.type) {
    case 'encryption.committed':
      return event.channelId
        ? [encryptionKeys.group(event.channelId), encryptionKeys.openedIn(event.channelId)]
        : [encryptionKeys.groups, encryptionKeys.allOpened];
    // Left: the commits of its group are no longer heard of.
    case 'channel.stale':
      return event.channelId
        ? [encryptionKeys.group(event.channelId), encryptionKeys.openedIn(event.channelId)]
        : [];
    // Who is in the channel changed, and so who waits to be taken into
    // its group or is in it and gone.
    case 'member.added':
    case 'member.removed':
      return event.channelId ? [encryptionKeys.group(event.channelId)] : [];
    // The same change heard on one's own topic, which also covers one made
    // while the conversation was being opened, before its topic was heard.
    case 'channel.advanced':
      return event.channelId && event.lastMetaSeq !== undefined && event.lastMetaSeq === event.seq
        ? [encryptionKeys.group(event.channelId)]
        : undefined;
    case 'encryption.welcomed':
      return [encryptionKeys.welcomes, encryptionKeys.groups, encryptionKeys.allOpened];
    case 'encryption.devices_changed':
      return [encryptionKeys.devices, encryptionKeys.groups, encryptionKeys.status];
    case 'encryption.keys_changed':
      return [encryptionKeys.keys, encryptionKeys.status];
    default:
      return undefined;
  }
};
