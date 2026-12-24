// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  CopyValue,
  Fact,
  FactList,
  Panel,
  PanelLead,
  Stack,
  TextField,
} from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { SettingsSection } from '../../../ui/page/settings';
import { ErrorText } from '../../../ui/ErrorText';
import {
  type CallSettings,
  useGoogleMeetSettings,
  useSetGoogleMeetSettings,
} from './callSettingsQueries';

/**
 * Google Meet in Administration → Google Workspace, once Google's OAuth
 * client is set up: the push endpoint to register at Pub/Sub, the topic
 * and its push account that bring the calls' transcripts, and what Google
 * brings.
 */
export function GoogleMeet() {
  const { t } = useTranslation();
  const settings = useGoogleMeetSettings();
  return (
    <>
      <Panel title={t('meetings.google.title')} heading={2}>
        <PanelLead>{t('meetings.google.intro')}</PanelLead>
        <Stack gap={24}>
          <ErrorText error={settings.error} />
          {settings.data && <Transcripts settings={settings.data} />}
        </Stack>
      </Panel>
      <Panel title={t('meetings.google.feature.title')} heading={2}>
        <Features transcripts={Boolean(settings.data?.pubsubTopic)} />
      </Panel>
    </>
  );
}

/** The push endpoint, and the topic with its account, changed together. */
function Transcripts({ settings }: { settings: CallSettings }) {
  const { t } = useTranslation();
  const id = useId();
  const save = useSetGoogleMeetSettings();
  const empty = { topic: settings.pubsubTopic ?? '', account: settings.pushServiceAccount ?? '' };
  const [form, setForm] = useState(empty);
  const field = (key: 'topic' | 'account', label: string, maxLength: number) => (
    <TextField
      id={`${id}-${key}`}
      label={label}
      value={form[key]}
      maxLength={maxLength}
      autoComplete="off"
      onChange={(event) => {
        setForm({ ...form, [key]: event.target.value });
      }}
    />
  );
  const topic = form.topic.trim();
  const account = form.account.trim();
  return (
    <>
      <FactList layout="stacked">
        <Fact label={t('meetings.google.push')}>
          <CopyValue
            value={settings.eventUrl}
            copyLabel={t('meetings.google.copyPush')}
            copiedLabel={t('meetings.google.copied')}
            failedLabel={t('ui.copyFailed')}
            mono
          />
        </Fact>
      </FactList>
      <SettingsSection
        title={t('meetings.google.events')}
        editLabel={t(settings.pubsubTopic ? 'meetings.google.change' : 'meetings.google.setUp')}
        saveLabel={t('meetings.google.save')}
        facts={<PushFacts settings={settings} />}
        onEdit={() => {
          setForm(empty);
          save.reset();
        }}
        onSave={(done) => {
          save.mutate(topic || account ? { pubsubTopic: topic, pushServiceAccount: account } : {}, {
            onSuccess: done,
          });
        }}
        saving={save.isPending}
      >
        {field('topic', t('meetings.google.pubsubTopic'), 300)}
        {field('account', t('meetings.google.pushServiceAccount'), 254)}
        <ErrorText error={save.error} invalid={t('meetings.google.invalid')} />
      </SettingsSection>
    </>
  );
}

/** The topic and its push account, or that no transcripts come in. */
function PushFacts({ settings }: { settings: CallSettings }) {
  const { t } = useTranslation();
  return (
    <FactList layout="stacked">
      <Fact label={t('meetings.google.pubsubTopic')} mono={Boolean(settings.pubsubTopic)}>
        {settings.pubsubTopic ?? t('meetings.google.noTranscripts')}
      </Fact>
      {settings.pubsubTopic && (
        <Fact label={t('meetings.google.pushServiceAccount')} mono>
          {settings.pushServiceAccount}
        </Fact>
      )}
    </FactList>
  );
}

/** What Google brings: calls, their transcripts with a topic, and each
 * person's own Google accounts, which they connect under Settings →
 * Connectors. */
function Features({ transcripts }: { transcripts: boolean }) {
  const { t } = useTranslation();
  return (
    <FactList layout="stacked">
      <Fact label={t('meetings.google.feature.calls')}>{t('meetings.google.feature.callsOn')}</Fact>
      <Fact label={t('meetings.google.feature.transcripts')}>
        {t(
          transcripts
            ? 'meetings.google.feature.transcriptsOn'
            : 'meetings.google.feature.transcriptsOff',
        )}
      </Fact>
      <Fact label={t('meetings.google.feature.personal')}>
        {t('meetings.google.feature.personalOn')}
      </Fact>
    </FactList>
  );
}
