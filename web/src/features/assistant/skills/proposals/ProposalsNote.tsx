// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Notice, NoticeBody, NoticeText, NoticeTitle } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import { useSkillProposals } from './proposalQueries';

/** Beside the skills, how many proposals wait for the caller, with the
 * way to them: a person's own and, for an admin, the organization's. */
export function ProposalsNote() {
  const { t } = useTranslation();
  const count = useSkillProposals().data?.length ?? 0;
  if (count === 0) return null;
  return (
    <Notice tone="warn">
      <NoticeText>
        <NoticeTitle>{t('skills.proposals.waiting', { count })}</NoticeTitle>
        <NoticeBody>
          <Link to="/settings/ai/skill-proposals">{t('skills.proposals.review')}</Link>
        </NoticeBody>
      </NoticeText>
    </Notice>
  );
}
