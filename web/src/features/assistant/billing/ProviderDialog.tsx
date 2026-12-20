// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Fact, FactList, Stack } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { RemovePanel, SideDialog } from '../../../ui/page/dialogs';
import { SettingsSection } from '../../../ui/page/settings';
import { ErrorText } from '../../../ui/ErrorText';
import {
  type AiProvider,
  useDeleteAiProvider,
  useReplaceAiProviderSecret,
  useSetAiProviderLimits,
} from './billingQueries';
import { LimitFields, limitsOf, limitText, SecretField } from './LimitFields';
import { useUsd } from '..';

/** One stored key, opened from its row: what it paid this month, its
 * limits, which change in place, and its secret, which can be replaced,
 * never read; and deleting it. */
export function ProviderDialog({
  aiProvider,
  onClose,
}: {
  aiProvider: AiProvider;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const usd = useUsd();
  const remove = useDeleteAiProvider(aiProvider.id);
  const title = t('billing.keys.keyTitle', {
    provider: aiProvider.provider,
    last4: aiProvider.last4,
  });
  return (
    <SideDialog eyebrow={t('billing.keys.eyebrow')} title={title} onClose={onClose}>
      <Stack gap={24}>
        <FactList layout="stacked">
          <Fact label={t('billing.keys.spentLabel')}>{usd(aiProvider.spentThisMonthUsd)}</Fact>
        </FactList>
        <Limits aiProvider={aiProvider} />
        <Replace aiProvider={aiProvider} />
        <RemovePanel
          title={t('billing.keys.delete', { key: title })}
          body={t('billing.keys.deleteBody')}
          remove={remove}
          onRemoved={onClose}
        >
          <ErrorText error={remove.error} />
        </RemovePanel>
      </Stack>
    </SideDialog>
  );
}

function Limits({ aiProvider }: { aiProvider: AiProvider }) {
  const { t } = useTranslation();
  const usd = useUsd();
  const set = useSetAiProviderLimits(aiProvider.id);
  const withPerson = aiProvider.scope === 'organization';
  const current = {
    monthly: limitText(aiProvider.monthlyLimitUsd),
    person: limitText(aiProvider.personLimitUsd),
  };
  const [value, setValue] = useState(current);
  const limit = (usdValue: number | undefined) =>
    usdValue === undefined ? t('billing.keys.noLimit') : usd(usdValue);
  return (
    <SettingsSection
      title={t('billing.keys.limits')}
      editLabel={t('billing.keys.changeLimits')}
      saveLabel={t('billing.keys.saveLimits')}
      facts={
        <>
          <FactList layout="stacked">
            <Fact label={t('billing.keys.monthlyLimit')}>{limit(aiProvider.monthlyLimitUsd)}</Fact>
            {withPerson && (
              <Fact label={t('billing.keys.personLimit')}>{limit(aiProvider.personLimitUsd)}</Fact>
            )}
          </FactList>
        </>
      }
      onEdit={() => {
        setValue(current);
        set.reset();
      }}
      onSave={(done) => {
        set.mutate(limitsOf(value, withPerson), { onSuccess: done });
      }}
      saving={set.isPending}
    >
      <LimitFields
        id={`key-${aiProvider.id}`}
        value={value}
        withPerson={withPerson}
        onChange={setValue}
      />
      <ErrorText error={set.error} invalid={t('billing.keys.invalid')} />
    </SettingsSection>
  );
}

function Replace({ aiProvider }: { aiProvider: AiProvider }) {
  const { t } = useTranslation();
  const replace = useReplaceAiProviderSecret(aiProvider.id);
  const [secret, setSecret] = useState('');
  return (
    <SettingsSection
      title={t('billing.keys.secret')}
      editLabel={t('billing.keys.replace')}
      saveLabel={t('billing.keys.replace')}
      facts={
        <>
          <FactList layout="stacked">
            <Fact label={t('billing.keys.endsIn')} mono>
              {`…${aiProvider.last4}`}
            </Fact>
          </FactList>
        </>
      }
      onEdit={() => {
        setSecret('');
        replace.reset();
      }}
      onSave={(done) => {
        replace.mutate(secret, { onSuccess: done });
      }}
      saving={replace.isPending}
    >
      <SecretField
        id={`key-${aiProvider.id}-secret`}
        label={t('billing.keys.newSecret')}
        value={secret}
        onChange={setSecret}
      />
      <ErrorText error={replace.error} invalid={t('billing.keys.invalid')} />
    </SettingsSection>
  );
}
