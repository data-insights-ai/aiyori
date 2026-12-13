// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type GroupList, type MessagePart, type NamedGroup, slot } from '../slots';
import type { Message } from './queries';
import { PartBoundary } from '../../ui/PartBoundary';

/** The parts features add to a message at one place, in their order. */
export function MessageParts({
  place,
  message,
  mine = false,
}: {
  place: MessagePart['place'];
  message: Message;
  mine?: boolean;
}) {
  return slot('messageParts')
    .filter((part) => part.place === place)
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
