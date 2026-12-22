// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Loading, Page, PageHeader, PageHeaderTitle } from '@data-insights-ai/ui';
import { getRouteApi, useNavigate } from '@tanstack/react-router';
import { useEffect } from 'react';
import { useTranslation } from 'react-i18next';

import { usePageTitle } from '../../../app/pageTitle';
import { ErrorText } from '../../../ui/ErrorText';
import { isMissing, MissingPage } from '../../../ui/page/missing';
import { messageLink } from '..';
import { useMessage } from './threadQueries';

const route = getRouteApi('/signed-in/messages/$messageId');

/**
 * /messages/$messageId is a message's permalink ("Copy link"): it opens
 * the channel at the message, or its thread at a reply, in place of
 * itself in the history. The API answers only those who may read the
 * message (`getMessage`); to anyone else it is not there, and the page
 * says only that.
 */
export function MessageRoute() {
  const { t } = useTranslation();
  const { messageId } = route.useParams();
  const message = useMessage(messageId);
  const navigate = useNavigate();
  usePageTitle(t('chat.link.title'));
  const m = message.data;
  useEffect(() => {
    if (!m) return;
    void navigate({ ...messageLink(m), replace: true });
  }, [m, navigate]);
  if (isMissing(message.error))
    return (
      <MissingPage
        kind={t('chat.link.title')}
        title={t('chat.link.missing')}
        body={t('chat.link.missingBody')}
      />
    );
  return (
    <Page width="list">
      <PageHeader>
        <PageHeaderTitle>{t('chat.link.title')}</PageHeaderTitle>
      </PageHeader>
      {message.isPending && <Loading label={t('ui.loading')} />}
      <ErrorText error={message.error} />
    </Page>
  );
}
