// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import { useNames } from '../people/directory';
import type { ChannelEntry } from './queries';

/** Who wrote an entry, when automation did (docs/explanation/documents-and-polls.md): "by assistant
 * Ann's helper", "for Ann, by Workflow: Standup" (a workflow's account is
 * named after it), "by a poll" (a closed poll's decision, linked to the
 * poll); undefined for a person's entry. */
export function useBy() {
  const { t } = useTranslation();
  const name = useNames();
  return (e: ChannelEntry): string | undefined => {
    const kind = e.by?.kind;
    if (kind === 'poll') return t('memory.by.poll');
    if (kind !== 'agent' && kind !== 'workflow') return undefined;
    if (!e.proposedBy) return t(`memory.by.${kind}Gone`);
    const values = { name: name(e.proposedBy), person: e.requestedBy ? name(e.requestedBy) : '' };
    return t(e.requestedBy ? `memory.by.${kind}For` : `memory.by.${kind}`, values);
  };
}
