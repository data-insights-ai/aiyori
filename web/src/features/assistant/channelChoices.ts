// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useChannelLookup } from '../chat/channels';
import { useMyChannels } from '../chat';
import { useMe } from '../identity';
import { useAssistants } from './queries';
import type { OwnerChoice } from './OneOf';

/** The channels a key or a skill can be added for among the caller's
 * conversations: not direct, not end-to-end encrypted, and owned by the
 * caller unless they are an admin, who finds any other with
 * `ChannelField`. `names` names any channel by id, by lookup. */
export function useChannelChoices(admin: boolean) {
  const mine = useMyChannels().data ?? [];
  const lookup = useChannelLookup();
  const names = {
    get: (id: string) => {
      const name = lookup(id)?.name;
      return name ? `#${name}` : undefined;
    },
  };
  const choices: OwnerChoice[] = mine
    .filter((c) => c.kind !== 'direct' && !c.encrypted && (admin || c.role === 'owner'))
    .map((c) => ({ id: c.id, name: `#${c.name ?? ''}` }));
  return { names, choices };
}

/** The caller and their own assistants, which they manage skills and
 * connectors of. */
export function useOwnAssistants() {
  const me = useMe().data;
  const assistants = (useAssistants().data ?? [])
    .filter((a) => me && a.ownerId === me.id)
    .map((a) => ({ id: a.id, name: a.displayName }));
  return { me, assistants };
}
