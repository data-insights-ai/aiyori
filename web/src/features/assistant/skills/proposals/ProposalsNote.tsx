// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Notice, NoticeBody, NoticeText, NoticeTitle, TextLink } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import { useProposals } from '../../../notify';

/** Beside the skills, how many proposals of skills wait for the caller,
 * with the way to Waiting for you in Activity, where each is decided. */
export function ProposalsNote() {
  const { t } = useTranslation();
  const count = useProposals('skill').data?.length ?? 0;
  if (count === 0) return null;
  return (
    <Notice tone="warn">
      <NoticeText>
        <NoticeTitle>{t('skills.proposals.waiting', { count })}</NoticeTitle>
        <NoticeBody>
          <TextLink render={<Link to="/activity" />}>{t('skills.proposals.review')}</TextLink>
        </NoticeBody>
      </NoticeText>
    </Notice>
  );
}
