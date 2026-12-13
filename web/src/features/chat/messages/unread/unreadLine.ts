// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useState } from 'react';

import type { Channel, Message } from '../..';

/**
 * The caller's read position as it was when the channel opened: '' for a
 * member who has read nothing, undefined for a visitor or until the
 * channel has loaded. Reading moves the position at once, so the line
 * stays where the reader left off until they open the channel again.
 */
function useReadPositionAtOpen(
  channelId: string,
  channel: Channel | undefined,
): string | undefined {
  const [seen, setSeen] = useState<{ channelId: string; at: string | undefined }>();
  if (channel?.id === channelId && seen?.channelId !== channelId) {
    const at = channel.role === undefined ? undefined : (channel.lastReadId ?? '');
    setSeen({ channelId, at });
    return at;
  }
  return seen?.channelId === channelId ? seen.at : undefined;
}

/** The first loaded message from someone else after the read position,
 * where the "new messages" line goes; ids grow with time. */
function firstUnread(
  items: Message[],
  readUpTo: string | undefined,
  me: string,
): Message | undefined {
  if (readUpTo === undefined) return undefined;
  return items.find((m) => m.id > readUpTo && m.authorId !== me && !m.deleted);
}

/** Where the "new messages" line goes in a channel, if anywhere, whether
 * the loaded pages reach back to the read position (for a member who has
 * read nothing, `readAt` '', to the oldest message), and that position. */
export function useNewMessagesLine(
  channelId: string,
  channel: Channel | undefined,
  list: { items: Message[]; fromOldest: boolean },
  me: string,
) {
  const readAtOpen = useReadPositionAtOpen(channelId, channel);
  const unread = firstUnread(list.items, readAtOpen, me);
  if (!unread || readAtOpen === undefined) return undefined;
  const loaded = readAtOpen === '' ? list.fromOldest : (list.items[0]?.id ?? '') <= readAtOpen;
  return { before: unread.id, loaded, readAt: readAtOpen };
}
