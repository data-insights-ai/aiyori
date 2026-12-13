// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Fact, FactList, Stack } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { RemovePanel, SideDialog } from '../../../ui/page/dialogs';
import { SettingsSection } from '../../../ui/page/settings';
import { ErrorText } from '../../../ui/ErrorText';
import {
  type AiKey,
  useDeleteAiKey,
  useReplaceAiKeySecret,
  useSetAiKeyLimits,
} from './billingQueries';
import { LimitFields, limitsOf, limitText, SecretField } from './LimitFields';
import { useUsd } from '..';

/** One stored key, opened from its row: what it paid this month, its
 * limits, which change in place, and its secret, which can be replaced,
 * never read; and deleting it. */
export function KeyDialog({ aiKey, onClose }: { aiKey: AiKey; onClose: () => void }) {
  const { t } = useTranslation();
  const usd = useUsd();
  const remove = useDeleteAiKey(aiKey.id);
  const title = t('billing.keys.keyTitle', { provider: aiKey.provider, last4: aiKey.last4 });
  return (
    <SideDialog eyebrow={t('billing.keys.eyebrow')} title={title} onClose={onClose}>
      <Stack gap={24}>
        <FactList layout="stacked">
          <Fact label={t('billing.keys.spentLabel')}>{usd(aiKey.spentThisMonthUsd)}</Fact>
        </FactList>
        <Limits aiKey={aiKey} />
        <Replace aiKey={aiKey} />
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

function Limits({ aiKey }: { aiKey: AiKey }) {
  const { t } = useTranslation();
  const usd = useUsd();
  const set = useSetAiKeyLimits(aiKey.id);
  const withPerson = aiKey.scope === 'organization';
  const current = {
    monthly: limitText(aiKey.monthlyLimitUsd),
    person: limitText(aiKey.personLimitUsd),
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
            <Fact label={t('billing.keys.monthlyLimit')}>{limit(aiKey.monthlyLimitUsd)}</Fact>
            {withPerson && (
              <Fact label={t('billing.keys.personLimit')}>{limit(aiKey.personLimitUsd)}</Fact>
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
        id={`key-${aiKey.id}`}
        value={value}
        withPerson={withPerson}
        onChange={setValue}
      />
      <ErrorText error={set.error} invalid={t('billing.keys.invalid')} />
    </SettingsSection>
  );
}

function Replace({ aiKey }: { aiKey: AiKey }) {
  const { t } = useTranslation();
  const replace = useReplaceAiKeySecret(aiKey.id);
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
              {`…${aiKey.last4}`}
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
        id={`key-${aiKey.id}-secret`}
        label={t('billing.keys.newSecret')}
        value={secret}
        onChange={setSecret}
      />
      <ErrorText error={replace.error} invalid={t('billing.keys.invalid')} />
    </SettingsSection>
  );
}
