// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Notice, NoticeBody, NoticeText, NoticeTitle, TextLink } from '@data-insights-ai/ui';
import { Link, useRouterState } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import { useProposals } from '../../notify';

/** Above every page but Activity, how many messages the person's agents
 * propose, with the way to Waiting for you, where each is sent, edited or
 * discarded. */
export function ProposalNotices() {
  const { t } = useTranslation();
  const path = useRouterState({ select: (s) => s.location.pathname });
  const count = useProposals('message').data?.length ?? 0;
  if (count === 0 || path === '/' || path === '/activity') return null;
  return (
    <Notice tone="neutral">
      <NoticeText>
        <NoticeTitle>{t('schedule.proposals.waiting', { count })}</NoticeTitle>
        <NoticeBody>
          <TextLink render={<Link to="/activity" />}>{t('schedule.proposals.review')}</TextLink>
        </NoticeBody>
      </NoticeText>
    </Notice>
  );
}
