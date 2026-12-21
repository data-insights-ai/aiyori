// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { RecordDetail, Select, Stack } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { Collection, RecordRow, useCreating, useOpened } from '../../../ui/lists/collection';
import { FormDialog } from '../../../ui/page/dialogs';
import { ErrorText } from '../../../ui/ErrorText';
import { type AiProviderScope, useAiProviders, useCreateAiProvider } from './billingQueries';
import { useUsd, useAssistantModels } from '..';
import { ProviderDialog } from './ProviderDialog';
import { LimitFields, limitsOf, type LimitText, SecretField } from './LimitFields';

/** The keys of one scope the caller manages, for a channel's those of
 * channelId (its Agents tab). "Add key" stores another; each row opens its
 * key. */
export function ProviderPanel({
  label,
  note,
  scope,
  channelId,
}: {
  label: string;
  note: string;
  scope: AiProviderScope;
  channelId?: string;
}) {
  const { t } = useTranslation();
  const usd = useUsd();
  const keys = useAiProviders(scope, channelId);
  const creating = useCreating();
  const opened = useOpened<string>();
  const open = keys.data?.find((k) => k.id === opened.opened);
  return (
    <Stack gap={16}>
      <Collection
        error={<ErrorText error={keys.error} />}
        title={label}
        note={note}
        newLabel={t('billing.keys.add')}
        onNew={creating.start}
        pending={keys.isPending}
        empty={
          keys.data?.length === 0 && {
            title: t('billing.keys.none'),
            body: t('billing.keys.noneBody'),
          }
        }
      >
        {keys.data?.map((k) => (
          <RecordRow
            key={k.id}
            title={t('billing.keys.keyTitle', { provider: k.provider, last4: k.last4 })}
            onOpen={() => {
              opened.open(k.id);
            }}
          >
            <RecordDetail>
              {t('billing.keys.spent', { amount: usd(k.spentThisMonthUsd) })}
            </RecordDetail>
          </RecordRow>
        ))}
      </Collection>
      {open && <ProviderDialog aiProvider={open} onClose={opened.close} />}
      {creating.opened && <AddKey scope={scope} channelId={channelId} onClose={creating.close} />}
    </Stack>
  );
}

/** Stores a new key: its provider, the key and its limits. */
function AddKey({
  scope,
  channelId,
  onClose,
}: {
  scope: AiProviderScope;
  channelId: string | undefined;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const create = useCreateAiProvider();
  const providers = [...new Set(useAssistantModels().data?.items.map((m) => m.provider))];
  const [provider, setProvider] = useState('');
  const [secret, setSecret] = useState('');
  const [limits, setLimits] = useState<LimitText>({ monthly: '', person: '' });
  const chosen = provider || providers[0] || '';
  return (
    <FormDialog
      eyebrow={t('billing.keys.eyebrow')}
      title={t('billing.keys.add')}
      submitLabel={t('billing.keys.add')}
      pending={create.isPending}
      onClose={onClose}
      onSubmit={() => {
        create.mutate(
          {
            scope,
            provider: chosen,
            key: secret,
            ...(scope === 'channel' && channelId ? { channelId } : {}),
            ...limitsOf(limits, scope === 'organization'),
          },
          { onSuccess: onClose },
        );
      }}
    >
      <KeyTarget
        id={id}
        providers={providers}
        provider={chosen}
        setProvider={setProvider}
        secret={secret}
        setSecret={setSecret}
      />
      <LimitFields
        id={id}
        value={limits}
        withPerson={scope === 'organization'}
        onChange={setLimits}
      />
      <ErrorText
        error={create.error}
        invalid={t('billing.keys.invalid')}
        conflict={t('billing.keys.conflict')}
      />
    </FormDialog>
  );
}

/** A new key's provider and the key. */
function KeyTarget({
  id,
  providers,
  provider,
  setProvider,
  secret,
  setSecret,
}: {
  id: string;
  providers: string[];
  provider: string;
  setProvider: (provider: string) => void;
  secret: string;
  setSecret: (secret: string) => void;
}) {
  const { t } = useTranslation();
  return (
    <>
      <Select
        id={`${id}-provider`}
        label={t('billing.keys.provider')}
        value={provider}
        onChange={(event) => {
          setProvider(event.target.value);
        }}
        required
      >
        {providers.map((p) => (
          <option key={p} value={p}>
            {p}
          </option>
        ))}
      </Select>
      <SecretField
        id={`${id}-secret`}
        label={t('billing.keys.secret')}
        value={secret}
        onChange={setSecret}
      />
    </>
  );
}
