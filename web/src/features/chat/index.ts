// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Chat's shared base, which every chat folder uses: the conversations' and
// messages' queries and keys, their pages, what a conversation is called, the
// parts features add to a message, the check before text the server
// reads goes into a channel, and the motion and shortcut rules.
export { bothWays, oldest, openPagesAt, replyPage } from './pages';
export { plainCached, plainOnly } from './encryptedHere';
export { ChannelNotices, MessageParts, useKnownGroups, useMentionAgents } from './parts';
export { readsNewest, useReadingNewest } from './readingNewest';
export { isolated, messageLink, placeLink, usePlaceName, useTitle } from './place';
export {
  chatKeys,
  messageQuery,
  newestOf,
  openMessagesAt,
  openNewestMessages,
  refetchNewestMessages,
  refetchNewestReplies,
  refetchShown,
  refetchStreamed,
  savedKeys,
  streamedOf,
  useChannel,
  useChannelChanged,
  useDeleteMessage,
  useEditMessage,
  useMembers,
  useMessage,
  useMessages,
  useMyChannels,
  usePostMessage,
} from './queries';
export { followPositions, positionsKey, positionsOf, threadPositionsKey } from './positions';
export type { Channel, Message, NewMessage } from './queries';
export { ServerText, useSealing, useServerText } from './serverText';
export { modalOpen, typingTarget, useModShortcut } from './shortcutGuards';
