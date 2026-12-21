// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { TextField } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { Collection } from '../../../ui/lists/collection';
import { PartBoundary } from '../../../ui/PartBoundary';
import { type ExternalAgentRef, slot } from '../../slots';
import {
  KeyList,
  NewKeyDialog,
  useAccountKeys,
  useCreateAccountKey,
  useRevokeAccountKey,
} from '../keys';

/** What the keys of an agent need of it: the role caps their scopes. */
type KeyHolder = Pick<components['schemas']['User'], 'id' | 'displayName' | 'role'>;

/** The name of a new outside agent. */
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
      label={t('identity.externalAgent.name')}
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
  account: KeyHolder;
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
        title={t('identity.externalAgent.keys')}
        {...(note === undefined ? {} : { note })}
        {...(issue
          ? {
              newLabel: t('identity.externalAgent.newKey', { name: account.displayName }),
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

/** What other features show of an outside agent, after its keys (slot
 * externalAgentParts): its webhook (integrations) and its opt-in
 * (invocations). */
export function AccountSlots({ account, set }: { account: ExternalAgentRef; set: boolean }) {
  return (
    <>
      {slot('externalAgentParts').map((Part, i) => (
        <PartBoundary key={i}>
          <Part account={account} set={set} />
        </PartBoundary>
      ))}
    </>
  );
}
