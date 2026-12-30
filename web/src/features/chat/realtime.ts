// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from '../../realtime/contract';
import { notifyKeys } from '../notify';
import { groupLinksKey } from './channels';
import { labelKeys } from './labels';
import { positionsKey, threadPositionsKey } from './positions';
import { chatKeys, reactionKeys, savedKeys } from './queries';

/** The queries a chat event makes stale; undefined for other events. The
 * event's data never goes into the cache: the refetch goes through the
 * API, which checks what one may see. */
export function chatEventKeys(event: RealtimeEvent): QueryKey[] | undefined {
  return (
    everyone[event.type] ??
    standingKeys(event) ??
    messageEvents(event) ??
    markKeys(event) ??
    reactionAndThreadKeys(event) ??
    linkKeys(event) ??
    labelEventKeys(event)
  );
}

/** A label created, renamed or deleted: the set and every channel's list,
 * which shows its name; one put on a channel or taken off: that channel's. */
function labelEventKeys(event: RealtimeEvent): QueryKey[] | undefined {
  if (event.type === 'labels.changed') return [labelKeys.all];
  if (event.type !== 'channel_labels.changed') return undefined;
  return event.channelId ? [labelKeys.channel(event.channelId)] : [];
}

// Events whose stale queries name nobody: news about anyone makes a list
// of everyone stale, the sidebar changed on another device that of this
// one. typing.started is the whole news; chat/presence/typing.ts keeps it.
const everyone: Partial<Record<string, QueryKey[]>> = {
  'sidebar.changed': [chatKeys.sidebar],
  // The channel.updated beside it refetches; the subscription the server
  // then drops comes back with a resync for members.
  'channel.private': [],
};

/** A pin changes its channel's pins; a save how its message shows
 * (savedKeys); a link preview that came or went its message, as an edit
 * does. Undefined for other events. */
function markKeys(event: RealtimeEvent): QueryKey[] | undefined {
  const channel = event.channelId;
  if (event.type === 'message.pinned' || event.type === 'message.unpinned')
    return channel ? [chatKeys.pins(channel)] : [];
  if (event.type === 'message.saved' || event.type === 'message.unsaved')
    return savedKeys(channel, event.messageId);
  if (event.type === 'message.previewed') return channel ? messageKeys(channel, event) : [];
  // A file of a message the malware scanner is done with shows anew.
  if (event.type === 'attachment.scanned' && event.messageId)
    return channel ? messageKeys(channel, event) : [];
  return undefined;
}

/** How a conversation stands: what the list and the inbox show of it,
 * which follow the positions (positionsKey, naming none: the sync says
 * which moved, and a busy conversation costs one sync a window). When it
 * is its name, settings or members that changed, or a message was
 * deleted (the change moved lastMetaSeq), also the conversation itself,
 * who is in it, whose presence one sees, the channel browser's member
 * counts, and what shows messages of it elsewhere: the saved ones and
 * those read by id. A message alone changes nothing the open
 * conversation's header shows. */
function advancedKeys(event: RealtimeEvent): QueryKey[] {
  const channel = event.channelId;
  const keys: QueryKey[] = [positionsKey()];
  if (!channel) return keys;
  if (event.lastMetaSeq === undefined || event.lastMetaSeq !== event.seq) return keys;
  keys.push(
    chatKeys.channel(channel),
    chatKeys.members(channel),
    chatKeys.presence,
    chatKeys.directory,
    chatKeys.saved,
    chatKeys.messagesByID,
  );
  return keys;
}

/** What a person hears of conversations they do not look at, on their own
 * topic, and what goes stale once they stop looking at one. Undefined for
 * other events. */
function standingKeys(event: RealtimeEvent): QueryKey[] | undefined {
  const channel = event.channelId;
  switch (event.type) {
    // How a conversation stands, told to its members whether they look at
    // it or not: its entry of the list, from which the inbox lists it too,
    // follows its positions; the conversation itself for when it is opened.
    case 'channel.advanced':
      return advancedKeys(event);
    // News in a thread the person follows, in a conversation they may not
    // look at: the followed threads follow the positions, which say the
    // thread moved, and the inbox lists its unread threads from them.
    case 'thread.advanced':
      return [positionsKey()];
    // Not from the server: the conversation's topic is followed only now,
    // after the page read it (centrifuge.ts). What may have come in between
    // is a message, also in the thread that is open, or a change of the
    // conversation itself.
    case 'channel.opened':
      return channel
        ? [chatKeys.channel(channel), chatKeys.newest(channel), ['chat', 'replies']]
        : [];
    // Not from the server: the last page that showed the conversation left
    // it (useTopic), so its changes are no longer heard. What was read of
    // it is stale and refetches when it is opened again.
    case 'channel.stale':
      return channel
        ? [
            chatKeys.channel(channel),
            chatKeys.members(channel),
            chatKeys.posters(channel),
            chatKeys.messages(channel),
            chatKeys.files(channel),
            chatKeys.pins(channel),
            groupLinksKey(channel),
            ['chat', 'replies'],
            ['chat', 'message'],
          ]
        : [];
    default:
      return undefined;
  }
}

function messageEvents(event: RealtimeEvent): QueryKey[] | undefined {
  const channel = event.channelId;
  switch (event.type) {
    case 'message.posted':
    case 'message.edited':
    case 'message.deleted':
      return channel ? messageKeys(channel, event) : [];
    // A change of a channel or its members leaves a system message; a new
    // name, topic, kind or archive changes its row in the directory.
    case 'channel.updated':
      return channel
        ? [
            chatKeys.channel(channel),
            positionsKey(channel),
            chatKeys.directory,
            chatKeys.newest(channel),
            chatKeys.posters(channel),
          ]
        : [chatKeys.mine, chatKeys.directory];
    case 'member.added':
    case 'member.removed':
      // Who shares a conversation changed, and so who sees whose presence
      // and the browser's member counts.
      return channel
        ? [
            chatKeys.channel(channel),
            chatKeys.members(channel),
            chatKeys.presence,
            chatKeys.directory,
            chatKeys.newest(channel),
          ]
        : [];
    case 'channels.changed':
      // With a conversation named, that one changed for the caller, and only
      // its entry refetches (positionsKey): a direct one with a person
      // disabled or enabled again, one joined or left. Naming none, the
      // list itself changed. The channel browser shows a page of channels
      // that no read by id has, and refetches it while it is open.
      return channel
        ? [positionsKey(channel), chatKeys.directory, chatKeys.channel(channel)]
        : [chatKeys.mine, chatKeys.directory];
    case 'channel.read':
    case 'mention.added':
      return [positionsKey(channel)];
    case 'resync':
      return [chatKeys.all, notifyKeys.all];
    default:
      return undefined;
  }
}

const acknowledgements = new Set(['message.acknowledged', 'message.unacknowledged']);

/** A reaction, an acknowledgement, an answer to a message's buttons and
 * form and its sender's change of them change how the message shows, on any page (every page
 * refetches); reading, following or unfollowing a thread, the followed
 * threads; an answer, the reply
 * and its thread. Undefined for other events. */
function reactionAndThreadKeys(event: RealtimeEvent): QueryKey[] | undefined {
  const { channelId, messageId } = event;
  if (event.type === 'answer.updated') return answerKeys(event);
  if (event.type === 'thread.read') return [threadsOf(event), notifyKeys.inbox];
  if (event.type === 'thread.followed' || event.type === 'thread.unfollowed')
    return followKeys(event);
  const shown =
    event.type.startsWith('reaction.') ||
    event.type.startsWith('interaction.') ||
    event.type === 'poll.closed' ||
    acknowledgements.has(event.type);
  if (!shown) return undefined;
  if (!channelId || !messageId) return [];
  return reactionKeys({ ...event, channelId, id: messageId });
}

/** The followed threads after a change of one: that thread by its
 * position, or every one when the event names none (all marked read). */
function threadsOf(event: RealtimeEvent): QueryKey {
  return event.threadRootId ? threadPositionsKey(event.threadRootId) : chatKeys.threads;
}

/** Following or unfollowing a thread changes the followed threads and how
 * its first message shows, as the thread's head and in its channel. */
function followKeys(event: RealtimeEvent): QueryKey[] {
  const keys: QueryKey[] = [threadsOf(event)];
  if (event.threadRootId) keys.push(chatKeys.message(event.threadRootId));
  if (event.channelId) keys.push(chatKeys.messages(event.channelId));
  return keys;
}

/** A message changes its channel's list, the message as a thread's head,
 * the thread it replies in with the followed threads, and when edited or
 * deleted the pins and saves that show it; a new or deleted one the
 * positions, which say how the conversation and the thread stand
 * (positionsKey). A new message in the channel or the thread needs only the newest
 * page of it; a reply changes its head's count, which may be on any page. */
function messageKeys(channel: string, event: RealtimeEvent): QueryKey[] {
  const fresh = event.type === 'message.posted' && !event.threadRootId;
  const keys: QueryKey[] = [fresh ? chatKeys.newest(channel) : chatKeys.messages(channel)];
  // A message brings or takes away files.
  keys.push(chatKeys.files(channel));
  if (event.type === 'message.posted' || event.type === 'message.deleted')
    keys.push(positionsKey());
  // An edit or delete changes the pins, saves and reminders that show the message.
  if (event.type !== 'message.posted')
    keys.push(chatKeys.pins(channel), chatKeys.saved, chatKeys.messagesByID, chatKeys.search);
  if (event.messageId) keys.push(chatKeys.message(event.messageId));
  if (event.threadRootId)
    keys.push(
      event.type === 'message.posted'
        ? chatKeys.newestReplies(event.threadRootId)
        : chatKeys.replies(event.threadRootId),
      chatKeys.message(event.threadRootId),
    );
  return keys;
}

/** An answer streams often: only the reply and its thread refetch, not
 * the channel's list or unread counts. An answer in a direct conversation
 * itself (docs/explanation/assistants.md#who-pays) has no thread: only that message refetches, patched
 * into the conversation's pages (chatKeys.streamed). */
function answerKeys(event: RealtimeEvent): QueryKey[] {
  const keys: QueryKey[] = [];
  if (event.messageId) keys.push(chatKeys.message(event.messageId));
  if (event.threadRootId) keys.push(chatKeys.replies(event.threadRootId));
  else if (event.channelId && event.messageId)
    keys.push(chatKeys.streamed(event.channelId, event.messageId));
  return keys;
}

/** A group linked or unlinked, or a member who came through one more or
 * one fewer: the channel's links and its members, who show their groups. */
function linkKeys(event: RealtimeEvent): QueryKey[] | undefined {
  if (event.type !== 'group_links.changed') return undefined;
  return event.channelId ? [groupLinksKey(event.channelId), chatKeys.members(event.channelId)] : [];
}
