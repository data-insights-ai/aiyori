// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  type GroupList,
  type MentionAgents,
  type MessagePart,
  type NamedGroup,
  slot,
} from '../slots';
import type { Channel, Message } from './queries';
import { PartBoundary } from '../../ui/PartBoundary';

/** The notices features add above a conversation's messages. */
export function ChannelNotices({ channel }: { channel: Channel }) {
  return slot('channelNotices').map((Part, i) => (
    <PartBoundary key={i}>
      <Part channel={channel} />
    </PartBoundary>
  ));
}

/** Without the invocations feature no agent that is no member is offered. */
const noAgents: MentionAgents = () => () => false;

/** Whether an agent that is no member may be mentioned in the
 * conversation (slot mentionAgents); undefined while it loads. */
export function useMentionAgents(channel: Channel | undefined): ReturnType<MentionAgents> {
  return (slot('mentionAgents')[0] ?? noAgents)(channel);
}

/** The parts features add to a message at one place, in their order. */
export function MessageParts({
  place,
  message,
  mine = false,
  sealed = false,
}: {
  place: MessagePart['place'];
  message: Message;
  mine?: boolean;
  /** In an end-to-end encrypted conversation: only the parts made for
   * one. */
  sealed?: boolean;
}) {
  return slot('messageParts')
    .filter((part) => part.place === place && (!sealed || part.sealed === true))
    .map(({ Part }, i) => (
      <PartBoundary key={i}>
        <Part message={message} mine={mine} />
      </PartBoundary>
    ));
}

/** Without the groups feature there are none. */
const noGroups: GroupList = () => undefined;

/** The groups the reader may mention and pick, as the groups feature
 * serves them (slot groups); undefined while they load, for a guest, and
 * without the feature. */
export function useKnownGroups(): readonly NamedGroup[] | undefined {
  return (slot('groups')[0] ?? noGroups)();
}
