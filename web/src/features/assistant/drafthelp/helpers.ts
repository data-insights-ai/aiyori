// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMe } from '../../identity';
import { useChannel } from '../../chat';
import { type Assistant, useAssistants } from '..';

/** The assistants that may write for the person, as the server picks
 * them: their own enabled ones, oldest first, then the organization's;
 * the first is the one that writes unless they choose another. */
function usable(all: readonly Assistant[], me: string | undefined): Assistant[] {
  const enabled = all.filter((a) => !a.disabled);
  const own = enabled
    .filter((a) => a.ownerId === me)
    .sort((a, b) => a.createdAt.localeCompare(b.createdAt));
  const shared = enabled.filter((a) => a.ownerId === undefined);
  const first = own.find((a) => a.default) ?? own[0] ?? shared.find((a) => a.default);
  const rest = [...own, ...shared].filter((a) => a !== first);
  return first ? [first, ...rest] : rest;
}

/** Who may help the person write in a conversation, none for a person
 * without an agent to use nor for a guest, who lists none; and whether
 * agents are off there. */
export function useHelpers(channelId: string) {
  const me = useMe().data?.id;
  const off = useChannel(channelId).data?.agentMode === 'off';
  return { helpers: usable(useAssistants().data ?? [], me), off };
}
