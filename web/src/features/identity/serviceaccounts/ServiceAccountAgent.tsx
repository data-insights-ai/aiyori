// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { FormDialog } from '../../../ui/page/dialogs';
import type { AgentPlace } from '../../slots';
import { type Role, RoleSelect } from '../accounts';
import { AccountNameField } from './AccountParts';
import { MyServiceAccountRecord } from './MyServiceAccounts';
import { useCreateExternalAgent } from './queries';
import { ServiceAccountRecord } from './ServiceAccounts';

// The agents that run outside on the Agents pages (slot agentKinds): the
// page lists every agent and asks where a new one runs; these are what
// an outside agent adds there.

/** The form of a new outside agent: in the settings one's own for an AI
 * tool, owned by the person, that others write to and mention; in the
 * administration the organization's, with its role. */
export function NewExternalAgent({
  place,
  onCreated,
  onClose,
}: {
  place: AgentPlace;
  onCreated: () => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const create = useCreateExternalAgent();
  const [name, setName] = useState('');
  const [role, setRole] = useState<Role>('member');
  const mine = place === 'settings';
  return (
    <FormDialog
      eyebrow={t('identity.service.eyebrow')}
      title={t('identity.service.new')}
      lede={mine ? t('identity.service.mine.newLede') : undefined}
      submitLabel={t('identity.service.create')}
      pending={create.isPending}
      onClose={onClose}
      onSubmit={() => {
        create.mutate(
          mine
            ? { displayName: name, owner: 'me' }
            : { displayName: name, owner: 'organization', role },
          {
            onSuccess: () => {
              onCreated();
              onClose();
            },
          },
        );
      }}
    >
      <AccountNameField id={id} value={name} onChange={setName} />
      {!mine && <RoleSelect value={role} onChange={setRole} withoutCompliance />}
      <ErrorText error={create.error} />
    </FormDialog>
  );
}

/** An outside agent opened from its row: one's own in the settings, as
 * an admin in the administration. */
export function ExternalAgentDialog({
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
