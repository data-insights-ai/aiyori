// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Notice, NoticeTitle } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import { SignInCallbackPage, signInAnswer, useFinishOnce } from '../../../app/signInCallback';
import { ErrorText } from '../../../ui/ErrorText';
import { useFinishMeetingSignIn } from '../meetingQueries';

/** /meetings/callback: where a meeting tool sends the browser back. It
 * connects the channel once, from this session, and leads back to it. */
export function MeetingCallbackPage() {
  const { t } = useTranslation();
  const { mutateAsync } = useFinishMeetingSignIn();
  // The meeting tool sends the code or an error, and its issuer.
  const finished = useFinishOnce(() => signInAnswer(['code', 'iss', 'error']), mutateAsync);
  const feed = finished.status === 'done' ? finished.data : undefined;
  return (
    <SignInCallbackPage
      title={t('meetings.tool.callback')}
      finishing={t('meetings.tool.finishing')}
      pending={finished.status === 'pending'}
    >
      {finished.status === 'nothing' && (
        <Notice tone="neutral" variant="line">
          <NoticeTitle>{t('meetings.tool.nothingToFinish')}</NoticeTitle>
        </Notice>
      )}
      {finished.status === 'failed' && (
        <ErrorText error={finished.error} invalid={t('meetings.tool.signInFailed')} />
      )}
      {feed && (
        <div role="status">
          <Notice tone="ok" variant="line">
            <NoticeTitle>
              {t('meetings.tool.connected', {
                name: t(`meetings.tool.tools.${feed.tool}`),
              })}
            </NoticeTitle>
          </Notice>
        </div>
      )}
      {feed && (
        <Link
          to="/channels/$channelId/details/$tab"
          params={{ channelId: feed.channelId, tab: 'meetings' }}
        >
          {t('meetings.tool.back')}
        </Link>
      )}
      {(finished.status === 'nothing' || finished.status === 'failed') && (
        <Link to="/channels">{t('meetings.tool.toChannels')}</Link>
      )}
    </SignInCallbackPage>
  );
}
