// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { TextField } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { Collection } from '../../../ui/lists/collection';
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
