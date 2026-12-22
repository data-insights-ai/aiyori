// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Fact, FactList, Loading, Stack } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { SettingsSection, useSettingsDraft } from '../../../ui/page/settings';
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

/** The periods as typed. */
interface Draft {
  messageDays: string;
  notificationReadDays: string;
  notificationDays: string;
}

const draftOf = (p: RetentionPolicy): Draft => ({
  messageDays: String(p.messageDays),
  notificationReadDays: String(p.notificationReadDays),
  notificationDays: String(p.notificationDays),
});

/** The three periods are stored as one: one left alone is sent as it is
 * stored now, not as it was when the form opened. */
const changeOn = (now: RetentionPolicy) => (draft: Draft, base: RetentionPolicy) => {
  const period = (key: keyof Draft) =>
    Number(draft[key]) === base[key] ? now[key] : Number(draft[key]);
  return {
    messageDays: period('messageDays'),
    notificationReadDays: period('notificationReadDays'),
    notificationDays: period('notificationDays'),
  };
};

function RetentionForm({ policy }: { policy: RetentionPolicy }) {
  const { t } = useTranslation();
  const days = useDays();
  const save = useSetRetentionPolicy();
  const { draft, set, section } = useSettingsDraft(policy, draftOf, changeOn(policy), save);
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
              runs: days(policy.agentRunDays),
              audit: days(policy.auditDays),
            })}
          </p>
        </Stack>
      }
      {...section}
    >
      <NumberField
        id="retention-messages"
        label={t('compliance.retention.messages')}
        hint={t('compliance.retention.messagesHint')}
        value={draft.messageDays}
        min={0}
        max={36500}
        onChange={(v) => {
          set({ messageDays: v });
        }}
      />
      <NumberField
        id="retention-read"
        label={t('compliance.retention.read')}
        hint={t('compliance.retention.readHint')}
        value={draft.notificationReadDays}
        min={1}
        max={3650}
        onChange={(v) => {
          set({ notificationReadDays: v });
        }}
      />
      <NumberField
        id="retention-all"
        label={t('compliance.retention.all')}
        hint={t('compliance.retention.allHint')}
        value={draft.notificationDays}
        min={1}
        max={3650}
        onChange={(v) => {
          set({ notificationDays: v });
        }}
      />
      <ErrorText error={save.error} invalid={t('compliance.invalid')} />
    </SettingsSection>
  );
}
