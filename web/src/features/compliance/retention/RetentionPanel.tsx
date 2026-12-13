// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Fact, FactList, Loading, Stack } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { SettingsSection } from '../../../ui/page/settings';
import { ErrorText } from '../../../ui/ErrorText';
import { NumberField } from '../../workspace/settings';
import { useDays, type RetentionPolicy, useRetentionPolicy, useSetRetentionPolicy } from '..';

/** /admin/retention: how long the workspace keeps messages and
 * notifications, and the server's fixed periods beside them. */
export function RetentionPanel() {
  const { t } = useTranslation();
  const policy = useRetentionPolicy();
  return (
    <Stack gap={16}>
      {policy.isPending && <Loading label={t('compliance.loading')} />}
      <ErrorText error={policy.error} />
      {policy.data && <RetentionForm policy={policy.data} />}
    </Stack>
  );
}

function RetentionForm({ policy }: { policy: RetentionPolicy }) {
  const { t } = useTranslation();
  const days = useDays();
  const save = useSetRetentionPolicy();
  const [messages, setMessages] = useState(String(policy.messageDays));
  const [read, setRead] = useState(String(policy.notificationReadDays));
  const [all, setAll] = useState(String(policy.notificationDays));
  return (
    <SettingsSection
      title={t('compliance.retention.periods')}
      facts={
        <Stack gap={12}>
          <p className="hint">{t('compliance.retention.hint')}</p>
          <FactList layout="stacked">
            <Fact label={t('compliance.retention.kept.messages')}>{days(policy.messageDays)}</Fact>
            <Fact label={t('compliance.retention.kept.read')}>
              {days(policy.notificationReadDays)}
            </Fact>
            <Fact label={t('compliance.retention.kept.all')}>{days(policy.notificationDays)}</Fact>
          </FactList>
          <p className="hint">
            {t('compliance.retention.fixed', {
              runs: days(policy.assistantRunDays),
              audit: days(policy.auditDays),
            })}
          </p>
        </Stack>
      }
      onEdit={() => {
        setMessages(String(policy.messageDays));
        setRead(String(policy.notificationReadDays));
        setAll(String(policy.notificationDays));
        save.reset();
      }}
      onSave={(done) => {
        save.mutate(
          {
            messageDays: Number(messages),
            notificationReadDays: Number(read),
            notificationDays: Number(all),
          },
          { onSuccess: done },
        );
      }}
      saving={save.isPending}
    >
      <NumberField
        id="retention-messages"
        label={t('compliance.retention.messages')}
        hint={t('compliance.retention.messagesHint')}
        value={messages}
        min={0}
        max={36500}
        onChange={setMessages}
      />
      <NumberField
        id="retention-read"
        label={t('compliance.retention.read')}
        hint={t('compliance.retention.readHint')}
        value={read}
        min={1}
        max={3650}
        onChange={setRead}
      />
      <NumberField
        id="retention-all"
        label={t('compliance.retention.all')}
        hint={t('compliance.retention.allHint')}
        value={all}
        min={1}
        max={3650}
        onChange={setAll}
      />
      <ErrorText error={save.error} invalid={t('compliance.invalid')} />
    </SettingsSection>
  );
}
