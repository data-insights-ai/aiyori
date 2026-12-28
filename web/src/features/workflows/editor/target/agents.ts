// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';

import { useAssistants } from '../../../assistant';
import { useMembers } from '../../../chat';
import { everyAgent, myExternalAgentKeys } from '../../../identity';
import { usePersonLookup } from '../../../people/directory';
import { useEditing } from '../context';

/** The outside agents the caller sees: their own, for an admin all. */
function useOutsideAgents() {
  return useQuery({
    queryKey: [...myExternalAgentKeys, 'seen'],
    queryFn: async () => (await everyAgent()).filter((a) => a.runtime === 'external'),
  });
}

/**
 * The agents a step may ask, by name: those that run in Aiyori the caller
 * sees, and those that run outside, the caller's own (an admin's: all) and
 * the members of the workflow's channel. Whether the owner may ask one in
 * the step's place the server decides when the step runs. The disabled
 * `chosen` one stays. Undefined until they are read.
 */
export function useAskableAgents(chosen: unknown): { id: string; name: string }[] | undefined {
  const { t } = useTranslation();
  const { home } = useEditing();
  const hosted = useAssistants().data;
  const seen = useOutsideAgents().data;
  const members = useMembers(home.channelId ?? '', home.channelId !== undefined).data ?? [];
  const lookup = usePersonLookup();
  if (!hosted || !seen) return undefined;
  const joined = members.flatMap(({ userId }) => {
    const entry = lookup(userId);
    return entry?.runtime === 'external' && !seen.some((a) => a.id === userId) ? [entry] : [];
  });
  const offered = (a: { id: string; disabled?: boolean }) => !a.disabled || a.id === chosen;
  return [
    ...hosted.filter(offered).map((a) => ({ id: a.id, name: a.displayName })),
    ...[...seen, ...joined].filter(offered).map((a) => ({
      id: a.id,
      name: t('workflows.editor.outsideAgent', { name: a.displayName }),
    })),
  ];
}
