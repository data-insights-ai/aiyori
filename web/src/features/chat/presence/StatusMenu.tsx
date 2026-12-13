// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import { isolated } from '..';
import { usePerson } from './peopleQueries';
import { StatusDialog } from './StatusDialog';

/** The account menu's status item in words: the person's status, or the
 * offer to set one. */
export function useMyStatusLabel(me: string): string {
  const { t } = useTranslation();
  const status = usePerson(me)?.status;
  const said = status ? [status.emoji, status.text].filter(Boolean).join(' ') : '';
  return said ? t('people.status.edit', { status: isolated(said) }) : t('people.status.set');
}

/** The dialog that sets, changes or clears the person's own status. */
export function MyStatusDialog({ me, onClose }: { me: string; onClose: () => void }) {
  const status = usePerson(me)?.status;
  return <StatusDialog current={status} onClose={onClose} />;
}
