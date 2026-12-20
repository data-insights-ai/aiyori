// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Loading,
  Notice,
  NoticeBody,
  NoticeText,
  NoticeTitle,
  Page,
  PageHeader,
  PageHeaderTitle,
} from '@data-insights-ai/ui';
import { useNavigate } from '@tanstack/react-router';
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { usePageTitle } from '../../../app/pageTitle';
import { ErrorText } from '../../../ui/ErrorText';
import { leaveFor } from '../../../ui/navigation/leave';
import { forgetAfterSignIn } from '../signin';
import { useStartOAuthRequest } from './queries';

type Refused = NonNullable<components['schemas']['OAuthStarted']['refused']>;

/** /connect?…: the authorization endpoint (docs/explanation/mcp-oauth.md). The query goes to
 * the server as it came, since the router's search parsing would change
 * values such as state. A request opens its consent page in place, so a
 * reload reads it again rather than starting another; an error the
 * client may see sends the browser back; a client or address the server
 * cannot trust is said here, as the browser must not go there. */
export function ConnectStartPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const start = useStartOAuthRequest();
  const [refused, setRefused] = useState<Refused>();
  const started = useRef(false);
  usePageTitle(t('identity.connect.title'));
  useEffect(() => {
    // Once: a second start would open a second request.
    if (started.current) return;
    started.current = true;
    forgetAfterSignIn();
    start.mutate(window.location.search.replace(/^\?/, ''), {
      onSuccess: (to) => {
        if (to.request)
          void navigate({
            to: '/connect/$requestId',
            params: { requestId: to.request.id },
            replace: true,
          });
        else if (to.redirectTo) leaveFor(to.redirectTo);
        else setRefused(to.refused ?? 'client');
      },
    });
  }, [navigate, start]);
  return (
    <Page width="form">
      <PageHeader>
        <PageHeaderTitle>{t('identity.connect.title')}</PageHeaderTitle>
      </PageHeader>
      {refused ? (
        <Notice tone="danger">
          <NoticeText>
            <NoticeTitle>{t(`identity.connect.refused.${refused}`)}</NoticeTitle>
            <NoticeBody>{t('identity.connect.refused.body')}</NoticeBody>
          </NoticeText>
        </Notice>
      ) : start.isError ? (
        <ErrorText error={start.error} />
      ) : (
        <Loading label={t('ui.loading')} />
      )}
    </Page>
  );
}
