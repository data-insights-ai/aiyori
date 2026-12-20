// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Loading, Stack } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import './externalAgents.css';
import type { components } from '../../../api/schema.gen';
import { ConfirmedRemoval, SideDialog } from '../../../ui/page/dialogs';
import { ErrorText } from '../../../ui/ErrorText';
import { useWorkspaceSettings } from '../../workspace';
import { useMe } from '../queries';
import { AccountKeys, AccountSlots } from './AccountParts';
import { useMyExternalAgents, useSetAgentDisabled } from './queries';
import { ExternalAgentRecord } from './ExternalAgents';

type Agent = components['schemas']['Agent'];

/** A new key of one's own outside agent starts at the conversations. */
const chatOnly = ['chat:read', 'chat:write'];

/** Whether the workspace lets the signed-in person create outside agents
 * and their keys (serviceAccountCreation); undefined until both answers
 * are in, so no key is offered too early. The server decides all the
 * same. */
function useMayCreate(): boolean | undefined {
  const settings = useWorkspaceSettings().data;
  const me = useMe().data;
  if (!settings || !me) return undefined;
  return settings.serviceAccountCreation === 'everyone' || me.role === 'admin';
}

/** One's own outside agent, opened from its row on Settings → Agents. */
export function MyExternalAgentRecord({
  agentId,
  onClose,
}: {
  agentId: string;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const list = useMyExternalAgents();
  const mayCreate = useMayCreate();
  const account = list.data?.find((a) => a.id === agentId);
  if (list.error) return <ErrorText error={list.error} />;
  if (!list.data) return <Loading label={t('ui.loading')} />;
  // Not one's own: the organization's, which only an admin sees here and
  // manages as on Administration → Agents.
  if (!account) return <ExternalAgentRecord agentId={agentId} onClose={onClose} />;
  return <MyAccountDialog account={account} mayCreate={mayCreate === true} onClose={onClose} />;
}

/** One's own outside agent: its keys, a new one (chat only to start
 * with) where the workspace lets them, and disabling it, which ends its
 * keys for good and so asks first. */
function MyAccountDialog({
  account,
  mayCreate,
  onClose,
}: {
  account: Agent;
  mayCreate: boolean;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const disable = useSetAgentDisabled();
  const name = account.displayName;
  return (
    <SideDialog
      eyebrow={t('identity.externalAgent.eyebrow')}
      title={name}
      lede={t('identity.externalAgent.mine.lede')}
      onClose={onClose}
    >
      <div className="service-account">
        <Stack gap={16}>
          <AccountKeys
            account={{ ...account, role: 'member' }}
            issue={mayCreate && !account.disabled}
            initialScopes={chatOnly}
          />
          <AccountSlots account={account} set={!account.disabled} />
          {account.disabled ? (
            <p className="hint">{t('identity.externalAgent.mine.disabled')}</p>
          ) : (
            <ConfirmedRemoval
              title={t('identity.admin.disableUser', { name })}
              body={t('identity.externalAgent.mine.disableHint')}
              confirmLabel={t('identity.externalAgent.mine.disable')}
              pending={disable.isPending}
              error={<ErrorText error={disable.error} />}
              remove={(close) => {
                disable.mutate({ agentId: account.id, disabled: true }, { onSuccess: close });
              }}
            />
          )}
        </Stack>
      </div>
    </SideDialog>
  );
}
