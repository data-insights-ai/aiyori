// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button } from '@data-insights-ai/ui';
import { Plus } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { useCreating } from '../../../ui/lists/collection';
import type { AgentPlace } from '../../slots';
import { MyServiceAccountRecord, NewMyServiceAccount, useMayCreate } from './MyServiceAccounts';
import { NewServiceAccount, ServiceAccountRecord } from './ServiceAccounts';

// The service accounts on the Agents pages (slot agentKinds): the page
// lists every agent; these are what a service account adds there.

/** Above the agents in the settings, where only admins create service
 * accounts: that the person cannot. */
export function ServiceAccountsLead({ place }: { place: AgentPlace }) {
  const { t } = useTranslation();
  const mayCreate = useMayCreate();
  if (place !== 'settings' || mayCreate !== false) return null;
  return <p className="hint">{t('identity.service.mine.adminsOnly')}</p>;
}

/** "New service account": one's own in the settings, where the workspace
 * lets the person; the organization's, with its role, in the
 * administration. */
export function NewServiceAccountAction({
  place,
  onCreated,
}: {
  place: AgentPlace;
  onCreated: () => void;
}) {
  const { t } = useTranslation();
  const creating = useCreating();
  const mayCreate = useMayCreate();
  if (place === 'settings' && !mayCreate) return null;
  const Dialog = place === 'settings' ? NewMyServiceAccount : NewServiceAccount;
  return (
    <>
      <Button variant="primary" size="sm" onClick={creating.start}>
        <Plus aria-hidden />
        {t('identity.service.new')}
      </Button>
      {creating.opened && <Dialog onCreated={onCreated} onClose={creating.close} />}
    </>
  );
}

/** A service account opened from its row: one's own in the settings, as
 * an admin in the administration. */
export function ServiceAccountDialog({
  agentId,
  place,
  onClose,
}: {
  agentId: string;
  place: AgentPlace;
  onClose: () => void;
}) {
  return place === 'settings' ? (
    <MyServiceAccountRecord agentId={agentId} onClose={onClose} />
  ) : (
    <ServiceAccountRecord agentId={agentId} onClose={onClose} />
  );
}
