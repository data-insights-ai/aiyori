// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Fact, FactList, TextField } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ConfirmedRemoval } from '../../../ui/page/dialogs';
import { SettingsSection } from '../../../ui/page/settings';
import { ErrorText } from '../../../ui/ErrorText';
import {
  type MeetingApp,
  type MeetingAppTool,
  useDeleteMeetingApp,
  useSetMeetingApp,
} from '../meetingQueries';

/** Where the tool's app sends people back and its events; before it is
 * set up, as the server says once it is. */
export function appUrls(tool: MeetingAppTool, app: MeetingApp | undefined) {
  const origin = window.location.origin;
  return {
    redirect: app?.redirectUrl ?? `${origin}/meetings/callback`,
    events: app?.eventUrl ?? `${origin}/api/v1/meeting-events/${tool}`,
  };
}

/** Removing the app, refused while a channel is connected to the tool. */
export function RemoveApp({ tool, name }: { tool: MeetingAppTool; name: string }) {
  const { t } = useTranslation();
  const remove = useDeleteMeetingApp();
  return (
    <ConfirmedRemoval
      title={t('meetings.app.remove', { name })}
      body={t('meetings.app.removeBody')}
      confirmLabel={t('meetings.app.removeConfirm')}
      pending={remove.isPending}
      error={<ErrorText error={remove.error} conflict={t('meetings.app.inUse', { name })} />}
      remove={(close) => {
        remove.mutate(tool, { onSettled: close });
      }}
    />
  );
}

/** The form's fields: the client ID and the secrets. */
type Form = Record<'clientId' | 'clientSecret' | 'webhookSecret', string>;

/** The app's client ID and secrets, which are never shown again. */
export function AppCredentials({
  tool,
  app,
}: {
  tool: MeetingAppTool;
  app: MeetingApp | undefined;
}) {
  const { t } = useTranslation();
  const id = useId();
  const save = useSetMeetingApp();
  const empty: Form = { clientId: app?.clientId ?? '', clientSecret: '', webhookSecret: '' };
  const [form, setForm] = useState(empty);
  const field = (key: keyof Form, type: 'text' | 'password') => (
    <TextField
      id={`${id}-${key}`}
      type={type}
      label={t(`meetings.app.${key}`)}
      value={form[key]}
      maxLength={key === 'clientId' ? 256 : 512}
      autoComplete="off"
      required
      onChange={(event) => {
        setForm({ ...form, [key]: event.target.value });
      }}
    />
  );
  return (
    <SettingsSection
      title={t('meetings.app.app')}
      editLabel={t(app ? 'meetings.app.change' : 'meetings.app.setUp', {
        name: t(`meetings.tool.tools.${tool}`),
      })}
      saveLabel={t('meetings.app.save')}
      facts={
        <FactList layout="stacked">
          <Fact label={t('meetings.app.clientId')} mono>
            {app?.clientId ?? '—'}
          </Fact>
        </FactList>
      }
      onEdit={() => {
        setForm(empty);
        save.reset();
      }}
      onSave={(done) => {
        save.mutate({ tool, body: form }, { onSuccess: done });
      }}
      saving={save.isPending}
    >
      <p className="hint">{t('meetings.app.secretsHint')}</p>
      {field('clientId', 'text')}
      {field('clientSecret', 'password')}
      {field('webhookSecret', 'password')}
      <ErrorText error={save.error} invalid={t('meetings.app.invalid')} />
    </SettingsSection>
  );
}
