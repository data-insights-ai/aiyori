// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Stack } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import './serviceAccounts.css';
import type { components } from '../../../api/schema.gen';
import { useCreating, useOpened } from '../../../ui/lists/collection';
import { ConfirmedRemoval, FormDialog, SideDialog } from '../../../ui/page/dialogs';
import { ErrorText } from '../../../ui/ErrorText';
import { useWorkspaceSettings } from '../../workspace';
import { useMe } from '../queries';
import { AccountKeys, AccountList, AccountNameField, AccountSlots } from './AccountParts';
import {
  useCreateMyServiceAccount,
  useDisableMyServiceAccount,
  useMyServiceAccounts,
} from './queries';

type User = components['schemas']['User'];

/** A new key of one's own service account starts at the conversations. */
const chatOnly = ['chat:read', 'chat:write'];

/** Whether the workspace lets the signed-in person create service
 * accounts and their keys (serviceAccountCreation); undefined until both
 * answers are in, so neither the hint nor New shows too early. The server
 * decides all the same. */
function useMayCreate(): boolean | undefined {
  const settings = useWorkspaceSettings().data;
  const me = useMe().data;
  if (!settings || !me) return undefined;
  return settings.serviceAccountCreation === 'everyone' || me.role === 'admin';
}

/** The person's own service accounts, for their AI tools: each its own
 * account, owned by them, that others write to and mention. "New service
 * account" creates one, where the workspace lets them; each row opens it
 * with its keys. */
export function MyServiceAccounts() {
  const { t } = useTranslation();
  const list = useMyServiceAccounts();
  const accounts = list.data ?? [];
  const mayCreate = useMayCreate();
  const creating = useCreating();
  const opened = useOpened<string>();
  const open = accounts.find((a) => a.id === opened.opened);
  return (
    <Stack gap={16}>
      <AccountList
        title={t('identity.service.title')}
        note={t('identity.service.mine.intro')}
        noneBody={t('identity.service.mine.noneBody')}
        accounts={accounts}
        list={list}
        {...(mayCreate ? { onNew: creating.start } : {})}
        onOpen={opened.open}
        detail={(a) =>
          a.disabled ? t('identity.service.mine.disabled') : t('identity.service.mine.active')
        }
      />
      {mayCreate === false && <p className="hint">{t('identity.service.mine.adminsOnly')}</p>}
      {open && (
        <MyAccountDialog account={open} mayCreate={mayCreate === true} onClose={opened.close} />
      )}
      {creating.opened && <NewMyServiceAccount onClose={creating.close} />}
    </Stack>
  );
}

function NewMyServiceAccount({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation();
  const id = useId();
  const create = useCreateMyServiceAccount();
  const [name, setName] = useState('');
  return (
    <FormDialog
      eyebrow={t('identity.service.eyebrow')}
      title={t('identity.service.new')}
      lede={t('identity.service.mine.newLede')}
      submitLabel={t('identity.service.create')}
      pending={create.isPending}
      onClose={onClose}
      onSubmit={() => {
        create.mutate(name, { onSuccess: onClose });
      }}
    >
      <AccountNameField id={id} value={name} onChange={setName} />
      <ErrorText error={create.error} />
    </FormDialog>
  );
}

/** One's own service account: its keys, a new one (chat only to start
 * with) where the workspace lets them, and disabling it, which ends its
 * keys for good and so asks first. */
function MyAccountDialog({
  account,
  mayCreate,
  onClose,
}: {
  account: User;
  mayCreate: boolean;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const disable = useDisableMyServiceAccount();
  const name = account.displayName;
  return (
    <SideDialog
      eyebrow={t('identity.service.eyebrow')}
      title={name}
      lede={t('identity.service.mine.lede')}
      onClose={onClose}
    >
      <div className="service-account">
        <Stack gap={16}>
          <AccountKeys
            account={account}
            issue={mayCreate && !account.disabled}
            initialScopes={chatOnly}
          />
          <AccountSlots account={account} set={!account.disabled} />
          {!account.disabled && (
            <ConfirmedRemoval
              title={t('identity.admin.disableUser', { name })}
              body={t('identity.service.mine.disableHint')}
              confirmLabel={t('identity.service.mine.disable')}
              pending={disable.isPending}
              error={<ErrorText error={disable.error} />}
              remove={(close) => {
                disable.mutate(account.id, { onSuccess: close });
              }}
            />
          )}
        </Stack>
      </div>
    </SideDialog>
  );
}
