// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type Channel, useChannel } from '../../..';

/** What the caller may add to a conversation. */
export interface Voice {
  post: boolean;
  react: boolean;
  reply: boolean;
}

/** What the caller may add to a conversation under its posting mode
 * (Channel.postingMode): messages, reactions and replies in threads. In
 * an announcement channel its owners, admins and posters do everything,
 * its readers react and reply as the channel allows. A channel read from
 * a list has no mayPost: there only its owner counts as a poster until
 * getChannel says. */
export function voiceIn(c: Channel): Voice {
  const post = c.mayPost ?? (c.postingMode !== 'announcement' || c.role === 'owner');
  return { post, react: post || c.readerReactions, reply: post || c.readerReplies };
}

/** voiceIn of a conversation as getChannel reads it; nothing while it
 * loads. */
export function useVoice(channelId: string): Voice {
  const channel = useChannel(channelId).data;
  return channel ? voiceIn(channel) : { post: false, react: false, reply: false };
}
