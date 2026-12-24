// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Loading, Stack, Toolbar } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import './externalAgents.css';
import type { components } from '../../../api/schema.gen';
import { SideDialog } from '../../../ui/page/dialogs';
import { ErrorText } from '../../../ui/ErrorText';
import { usePeople } from '../../people/directory';
import { AccountKeys, AccountSlots } from './AccountParts';
import { useExternalAgent, useSetAgentDisabled } from './queries';

type User = components['schemas']['User'];

/** An outside agent opened from its row on Administration → Agents: the
 * organization's, which act only through keys, and people's own for
 * their AI tools. */
export function ExternalAgentRecord({
  agentId,
  onClose,
}: {
  agentId: string;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const found = useExternalAgent(agentId);
  const account = found.data;
  if (!account)
    return found.error ? <ErrorText error={found.error} /> : <Loading label={t('ui.loading')} />;
  return <AccountDialog account={account} onClose={onClose} />;
}

/** An outside agent, opened from its row: its keys, a new one, and
 * disabling it, which ends its keys at once, or enabling it again. A
 * person's own takes keys from its owner only, so it acts for nobody
 * else's tool; an admin revokes them and disables it. */
function AccountDialog({ account, onClose }: { account: User; onClose: () => void }) {
  const { t } = useTranslation();
  const people = usePeople();
  const owner = account.ownerId;
  const access = useSetAgentDisabled();
  return (
    <SideDialog
      eyebrow={t('identity.externalAgent.eyebrow')}
      title={account.displayName}
      lede={
        owner
          ? t('identity.externalAgent.ownedBy', { name: people(owner).displayName })
          : t(`identity.role.${account.role}`)
      }
      onClose={onClose}
    >
      <div className="service-account">
        <Stack gap={16}>
          <AccountKeys
            account={account}
            issue={!owner}
            {...(owner ? { note: t('identity.externalAgent.ownersKeys') } : {})}
          />
          <AccountSlots account={account} set={!owner && !account.disabled} />
          <p className="hint">{t('identity.externalAgent.disableHint')}</p>
          <Toolbar align="end">
            <Button
              variant={account.disabled ? 'secondary' : 'danger'}
              wrap
              loading={access.isPending}
              onClick={() => {
                access.mutate({ agentId: account.id, disabled: !account.disabled });
              }}
            >
              {t(account.disabled ? 'identity.admin.enableUser' : 'identity.admin.disableUser', {
                name: account.displayName,
              })}
            </Button>
          </Toolbar>
          <ErrorText error={access.error} />
        </Stack>
      </div>
    </SideDialog>
  );
}
