// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Stack, TextField } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { Collection, RecordRow, useCreating, useOpened } from '../../../ui/lists/collection';
import { DangerPanel, FormDialog } from '../../../ui/page/dialogs';
import { ErrorText } from '../../../ui/ErrorText';
import { AccountField } from '../../identity/accounts';
import { type AiPersonLimit, useAiPersonLimits, useSetAiPersonLimit } from './billingQueries';
import { useUsd } from '..';
import { useNames } from '../../people/directory';

/** The people with a monthly limit of their own on the organization's
 * keys, in place of the keys' default; for admins. "Set a limit" gives
 * one; a row opens its limit to change or remove. */
export function PersonLimitsPanel() {
  const { t } = useTranslation();
  const usd = useUsd();
  const limits = useAiPersonLimits();
  const name = useNames();
  const creating = useCreating();
  const opened = useOpened<string>();
  const open = limits.data?.find((l) => l.userId === opened.opened);
  return (
    <Stack gap={16}>
      <Collection
        error={<ErrorText error={limits.error} />}
        title={t('billing.persons.title')}
        note={t('billing.persons.intro')}
        newLabel={t('billing.persons.new')}
        onNew={creating.start}
        pending={limits.isPending}
        empty={
          limits.data?.length === 0 && {
            title: t('billing.persons.none'),
            body: t('billing.persons.noneBody'),
          }
        }
      >
        {limits.data?.map((l) => (
          <RecordRow
            key={l.userId}
            title={t('billing.persons.entry', {
              name: name(l.userId),
              amount: usd(l.monthlyLimitUsd),
            })}
            onOpen={() => {
              opened.open(l.userId);
            }}
          />
        ))}
      </Collection>
      {open && <LimitDialog limit={open} name={name(open.userId)} onClose={opened.close} />}
      {creating.opened && <LimitDialog onClose={creating.close} />}
    </Stack>
  );
}

/** Sets a person's own limit: a new one for a person found by name, or
 * the one of `limit`, which it also removes. */
function LimitDialog({
  limit,
  name = '',
  onClose,
}: {
  limit?: AiPersonLimit;
  name?: string;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const set = useSetAiPersonLimit();
  const [person, setPerson] = useState(limit?.userId ?? '');
  const [amount, setAmount] = useState(limit ? String(limit.monthlyLimitUsd) : '');
  return (
    <FormDialog
      eyebrow={t('billing.persons.eyebrow')}
      title={limit ? name : t('billing.persons.new')}
      submitLabel={t('billing.persons.set')}
      pending={set.isPending}
      canSubmit={person !== ''}
      onClose={onClose}
      onSubmit={() => {
        set.mutate({ userId: person, usd: Number(amount) }, { onSuccess: onClose });
      }}
    >
      {!limit && (
        // A search, not a list of everyone: it works with thousands.
        <AccountField
          id={`${id}-person`}
          label={t('billing.persons.person')}
          value={person}
          onChange={setPerson}
          kind="person"
        />
      )}
      <TextField
        id={`${id}-limit`}
        label={t('billing.persons.limit')}
        type="number"
        inputMode="decimal"
        min={0}
        max={1000000}
        step={0.01}
        value={amount}
        onChange={(event) => {
          setAmount(event.target.value);
        }}
        required
      />
      <ErrorText error={set.error} invalid={t('billing.keys.invalid')} />
      {limit && (
        <DangerPanel
          actions={[
            {
              title: t('billing.persons.remove', { name }),
              body: t('billing.persons.removeBody'),
              pending: set.isPending,
              onClick: () => {
                set.mutate({ userId: limit.userId, usd: null }, { onSuccess: onClose });
              },
            },
          ]}
        />
      )}
    </FormDialog>
  );
}
