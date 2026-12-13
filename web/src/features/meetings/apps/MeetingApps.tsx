// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Fact,
  FactList,
  RecordDetail,
  RecordStatus,
  Stack,
  StatusPill,
} from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';
import { useNavigate } from '@tanstack/react-router';

import { Collection, RecordRow, useOpened } from '../../../ui/lists/collection';
import { SideDialog } from '../../../ui/page/dialogs';
import { useGoogleClient } from '../../google';
import { ErrorText } from '../../../ui/ErrorText';
import { appTools, type MeetingApp, type MeetingAppTool, useMeetingApps } from '../meetingQueries';
import { AppCredentials, appUrls, RemoveApp } from './AppCredentials';

/** A tool's status: set up or not. */
function Status({ ready }: { ready: boolean }) {
  const { t } = useTranslation();
  return (
    <RecordStatus>
      <StatusPill tone={ready ? 'ok' : 'neutral'} track="prose">
        {t(ready ? 'meetings.app.ready' : 'meetings.app.notSet')}
      </StatusPill>
    </RecordStatus>
  );
}

/** Administration → Meeting tools: Zoom, set up with the workspace's app
 * at it or not, opens in its dialog with the URLs that app needs, its
 * credentials and removing it; Google Meet, set up with Google's OAuth
 * client, opens Google Workspace. */
export function MeetingApps() {
  const { t } = useTranslation();
  const apps = useMeetingApps();
  const google = useGoogleClient();
  const opened = useOpened<MeetingAppTool>();
  const navigate = useNavigate();
  const byTool = new Map(apps.data?.map((a) => [a.tool, a]));
  return (
    <Stack gap={16}>
      <Collection
        error={<ErrorText error={apps.error ?? google.error} />}
        title={t('meetings.app.title')}
        note={t('meetings.app.intro')}
        pending={apps.isPending}
        empty={false}
      >
        {appTools.map((tool) => (
          <RecordRow
            key={tool}
            title={t(`meetings.tool.tools.${tool}`)}
            onOpen={() => {
              opened.open(tool);
            }}
          >
            <Status ready={byTool.has(tool)} />
            <RecordDetail>{byTool.get(tool)?.clientId ?? '—'}</RecordDetail>
          </RecordRow>
        ))}
        <RecordRow
          title={t('meetings.tool.tools.google')}
          onOpen={() => {
            void navigate({ to: '/admin/google-workspace' });
          }}
        >
          <Status ready={Boolean(google.app)} />
          <RecordDetail>{google.app?.clientId ?? '—'}</RecordDetail>
        </RecordRow>
      </Collection>
      {opened.opened && (
        <MeetingAppDialog
          tool={opened.opened}
          app={byTool.get(opened.opened)}
          onClose={opened.close}
        />
      )}
    </Stack>
  );
}

/** One tool: the URLs to register in its app, the app's credentials,
 * changed with Edit, and removing it after a confirmation. */
function MeetingAppDialog({
  tool,
  app,
  onClose,
}: {
  tool: MeetingAppTool;
  app: MeetingApp | undefined;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const name = t(`meetings.tool.tools.${tool}`);
  const urls = appUrls(tool, app);
  return (
    <SideDialog
      eyebrow={t('meetings.app.title')}
      title={name}
      lede={t(app ? 'meetings.app.ready' : 'meetings.app.notSet')}
      onClose={onClose}
    >
      <Stack gap={24}>
        <FactList layout="stacked">
          <Fact label={t('meetings.app.redirectLabel')} mono>
            {urls.redirect}
          </Fact>
          <Fact label={t('meetings.app.eventsLabel')} mono>
            {urls.events}
          </Fact>
        </FactList>
        <AppCredentials tool={tool} app={app} />
        {app && <RemoveApp tool={tool} name={name} />}
      </Stack>
    </SideDialog>
  );
}
