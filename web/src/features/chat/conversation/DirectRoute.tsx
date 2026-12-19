// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Page, PageHeader, PageHeaderTitle } from '@data-insights-ai/ui';
import { getRouteApi, useNavigate } from '@tanstack/react-router';
import { useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';

import { usePageTitle } from '../../../app/pageTitle';
import { ErrorText } from '../../../ui/ErrorText';
import { useOpenDirect } from '../channels';

const route = getRouteApi('/signed-in/direct/$userId');

/** /direct/$userId opens the direct conversation with someone, as "Message"
 * on a profile links it, and stands in for it in the history. Opening is
 * idempotent: the server returns the existing conversation. */
export function DirectRoute() {
  const { t } = useTranslation();
  const { userId } = route.useParams();
  const open = useOpenDirect();
  const navigate = useNavigate();
  const opened = useRef('');
  usePageTitle(t('chat.direct.opening'));
  useEffect(() => {
    if (userId === '' || opened.current === userId) return;
    opened.current = userId;
    open.mutate([userId], {
      onSuccess: (c) => {
        void navigate({ to: '/channels/$channelId', params: { channelId: c.id }, replace: true });
      },
    });
  }, [userId, open, navigate]);
  return (
    <Page width="list">
      <PageHeader>
        <PageHeaderTitle>{t('chat.direct.opening')}</PageHeaderTitle>
      </PageHeader>
      <ErrorText error={open.error} />
    </Page>
  );
}
