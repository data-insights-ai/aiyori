// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Stack, TextLink, Toolbar } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import './serviceAccounts.css';
import type { components } from '../../../api/schema.gen';
import { useCreating, useOpened } from '../../../ui/lists/collection';
import { FormDialog, SideDialog } from '../../../ui/page/dialogs';
import { useSetDisabled, useUserPages } from '..';
import { ErrorText } from '../../../ui/ErrorText';
import { type Role, RoleSelect } from '../accounts';
import { useCreateServiceAccount } from '../keys';
import { AutoLoad } from '../../../ui/lists/LoadMore';
import { usePeople } from '../../people/directory';
import { AccountKeys, AccountList, AccountNameField, AccountSlots } from './AccountParts';

type User = components['schemas']['User'];

/** Accounts for scripts and integrations, which act only through keys,
 * and people's own for their AI tools; read a page at a time. "New
 * service account" creates one; each row opens the account with its keys. */
export function ServiceAccounts() {
  const { t } = useTranslation();
  const list = useUserPages('', 'service', 50);
  const accounts = list.data?.pages.flatMap((p) => p.items) ?? [];
  const creating = useCreating();
  const opened = useOpened<string>();
  const open = accounts.find((a) => a.id === opened.opened);
  const people = usePeople();
  return (
    <Stack gap={16}>
      <AccountList
        title={t('identity.service.title')}
        note={t('identity.service.intro')}
        noneBody={t('identity.service.noneBody')}
        accounts={accounts}
        list={list}
        onNew={creating.start}
        onOpen={opened.open}
        detail={(a) => (
          <>
            {a.scimConnection
              ? t('identity.service.scim', { name: a.scimConnection.providerName })
              : a.ownerId
                ? t('identity.service.ownedBy', { name: people(a.ownerId).displayName })
                : t(`identity.role.${a.role}`)}
            {a.disabled && ` · ${t('identity.admin.disabled')}`}
          </>
        )}
      >
        <AutoLoad list={list} />
      </AccountList>
      {open &&
        (open.scimConnection ? (
          <ConnectionAccountDialog account={open} onClose={opened.close} />
        ) : (
          <AccountDialog account={open} onClose={opened.close} />
        ))}
      {creating.opened && <NewServiceAccount onClose={creating.close} />}
    </Stack>
  );
}

function NewServiceAccount({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation();
  const id = useId();
  const create = useCreateServiceAccount();
  const [name, setName] = useState('');
  const [role, setRole] = useState<Role>('member');
  return (
    <FormDialog
      eyebrow={t('identity.service.eyebrow')}
      title={t('identity.service.new')}
      submitLabel={t('identity.service.create')}
      pending={create.isPending}
      onClose={onClose}
      onSubmit={() => {
        create.mutate({ displayName: name, role }, { onSuccess: onClose });
      }}
    >
      <AccountNameField id={id} value={name} onChange={setName} />
      <RoleSelect value={role} onChange={setRole} withoutCompliance />
      <ErrorText error={create.error} />
    </FormDialog>
  );
}

/** A provisioning connection's service account: read-only, its key the
 * connection's (the key operations answer 409), so it links there. */
function ConnectionAccountDialog({ account, onClose }: { account: User; onClose: () => void }) {
  const { t } = useTranslation();
  const name = account.scimConnection?.providerName ?? '';
  return (
    <SideDialog
      eyebrow={t('identity.service.eyebrow')}
      title={account.displayName}
      lede={t('identity.service.scim', { name })}
      onClose={onClose}
    >
      <Stack gap={12}>
        <p>{t('identity.service.scimBody', { name })}</p>
        <TextLink render={<Link to="/admin/provisioning" onClick={onClose} />}>
          {t('identity.service.scimLink', { name })}
        </TextLink>
      </Stack>
    </SideDialog>
  );
}

/** A service account, opened from its row: its keys, a new one, and
 * disabling it, which ends its keys at once, or enabling it again. A
 * person's own takes keys from its owner only, so it acts for nobody
 * else's tool; an admin revokes them and disables it. */
function AccountDialog({ account, onClose }: { account: User; onClose: () => void }) {
  const { t } = useTranslation();
  const people = usePeople();
  const owner = account.ownerId;
  const access = useSetDisabled();
  return (
    <SideDialog
      eyebrow={t('identity.service.eyebrow')}
      title={account.displayName}
      lede={
        owner
          ? t('identity.service.ownedBy', { name: people(owner).displayName })
          : t(`identity.role.${account.role}`)
      }
      onClose={onClose}
    >
      <div className="service-account">
        <Stack gap={16}>
          <AccountKeys
            account={account}
            issue={!owner}
            {...(owner ? { note: t('identity.service.ownersKeys') } : {})}
          />
          <AccountSlots account={account} set={!owner && !account.disabled} />
          <p className="hint">{t('identity.service.disableHint')}</p>
          <Toolbar align="end">
            <Button
              variant={account.disabled ? 'secondary' : 'danger'}
              loading={access.isPending}
              onClick={() => {
                access.mutate({ userId: account.id, disabled: !account.disabled });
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
