// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { mockRealtime } from '../../../mocks/realtime';
import { addMessage } from './chatState';

type Channel = components['schemas']['Channel'];

type SystemEvent = components['schemas']['SystemEvent'];

/** A system message by author, as the server posts it beside a change:
 * no text, and no message.posted (the change's own event refetches); the
 * seed gives it its time. */
export function addSystem(
  channelId: string,
  authorId: string,
  system: SystemEvent,
  createdAt?: string,
) {
  const m = addMessage(channelId, authorId, '', createdAt === undefined ? {} : { createdAt });
  m.system = system;
  return m;
}

/** userId came into the channel (in) or left it: by themselves, joined or
 * left; by `by`, added or removed. */
export function membershipLine(channelId: string, userId: string, by: string, inside: boolean) {
  if (by === userId) addSystem(channelId, userId, { kind: inside ? 'joined' : 'left' });
  else addSystem(channelId, by, { kind: inside ? 'added' : 'removed', userId });
}

/** The lines of a change of a channel's name, topic, description and
 * archive state, and the event that tells its readers. */
export function recordChanges(before: Channel, after: Channel, by: string) {
  const texts = [
    ['renamed', before.name, after.name],
    ['topic', before.topic, after.topic],
    ['description', before.description, after.description],
  ] as const;
  for (const [kind, from = '', to = ''] of texts)
    if (from !== to) addSystem(after.id, by, { kind, from, to });
  if (before.archived !== after.archived)
    addSystem(after.id, by, { kind: after.archived ? 'archived' : 'unarchived' });
  mockRealtime.emit(`channel:${after.id}`, { type: 'channel.updated', channelId: after.id });
}
