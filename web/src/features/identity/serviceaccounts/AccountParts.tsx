// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { RecordDetail, TextField } from '@data-insights-ai/ui';
import { type ReactNode, useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { Collection, RecordRow } from '../../../ui/lists/collection';
import { ErrorText } from '../../../ui/ErrorText';
import { PartBoundary } from '../../../ui/PartBoundary';
import { slot } from '../../slots';
import {
  KeyList,
  NewKeyDialog,
  useAccountKeys,
  useCreateAccountKey,
  useRevokeAccountKey,
} from '../keys';

type User = components['schemas']['User'];

/** A list of service accounts, the workspace's or one's own: each row
 * opens its account, detail says what it is; New only with onNew. */
export function AccountList({
  title,
  note,
  noneBody,
  accounts,
  list,
  onNew,
  onOpen,
  detail,
  children,
}: {
  title: string;
  note: string;
  noneBody: string;
  accounts: User[];
  list: { error: Error | null; isPending: boolean; isSuccess: boolean };
  onNew?: () => void;
  onOpen: (id: string) => void;
  detail: (a: User) => ReactNode;
  children?: ReactNode;
}) {
  const { t } = useTranslation();
  return (
    <Collection
      error={<ErrorText error={list.error} />}
      title={title}
      note={note}
      {...(onNew ? { newLabel: t('identity.service.new'), onNew } : {})}
      pending={list.isPending}
      empty={
        list.isSuccess &&
        accounts.length === 0 && { title: t('identity.service.none'), body: noneBody }
      }
    >
      {accounts.map((a) => (
        <RecordRow
          key={a.id}
          title={a.displayName}
          onOpen={() => {
            onOpen(a.id);
          }}
        >
          <RecordDetail>{detail(a)}</RecordDetail>
        </RecordRow>
      ))}
      {children}
    </Collection>
  );
}

/** The name of a new service account. */
export function AccountNameField({
  id,
  value,
  onChange,
}: {
  id: string;
  value: string;
  onChange: (name: string) => void;
}) {
  const { t } = useTranslation();
  return (
    <TextField
      id={`${id}-name`}
      label={t('identity.service.name')}
      value={value}
      onChange={(event) => {
        onChange(event.target.value);
      }}
      required
      maxLength={100}
    />
  );
}

/** An account's keys, with New key when issue is true (else note says
 * why not); a new key starts at initialScopes. Its dialog opens over the
 * account, so Cancel or Done lands back on its New key. */
export function AccountKeys({
  account,
  issue,
  note,
  initialScopes,
}: {
  account: User;
  issue: boolean;
  note?: string;
  initialScopes?: string[];
}) {
  const { t } = useTranslation();
  const keys = useAccountKeys(account.id);
  const create = useCreateAccountKey(account.id);
  const revoke = useRevokeAccountKey(account.id);
  const [creating, setCreating] = useState(false);
  return (
    <>
      <Collection
        title={t('identity.service.keys')}
        {...(note === undefined ? {} : { note })}
        {...(issue
          ? {
              newLabel: t('identity.service.newKey', { name: account.displayName }),
              onNew: () => {
                create.reset();
                setCreating(true);
              },
            }
          : {})}
      >
        <KeyList keys={keys} revoke={revoke} account={account.id} />
      </Collection>
      {creating && (
        <NewKeyDialog
          create={create}
          role={account.role}
          owner={account.id}
          {...(initialScopes ? { initialScopes } : {})}
          onClose={() => {
            setCreating(false);
          }}
        />
      )}
    </>
  );
}

/** What other features show of a service account, after its keys (slot
 * serviceAccountParts): its webhook (integrations). */
export function AccountSlots({ account, set }: { account: User; set: boolean }) {
  return (
    <>
      {slot('serviceAccountParts').map((Part, i) => (
        <PartBoundary key={i}>
          <Part account={account} set={set} />
        </PartBoundary>
      ))}
    </>
  );
}
