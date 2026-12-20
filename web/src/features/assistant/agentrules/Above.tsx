// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Notice, NoticeBody, NoticeText, NoticeTitle, TextLink } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import { useMe } from '../../identity';

/** Where a scope's rules for agents stand: after Aiyori's own and the
 * workspace's, which an admin opens from here. */
export function Above({ scope }: { scope: 'organization' | 'channel' | 'person' | 'agent' }) {
  const { t } = useTranslation();
  const admin = useMe().data?.role === 'admin';
  return (
    <Notice>
      <NoticeText>
        <NoticeTitle>{t('agentRules.above.title')}</NoticeTitle>
        <NoticeBody>
          {t(`agentRules.above.${scope}`)}
          {admin && scope !== 'organization' && (
            <>
              {' '}
              <TextLink render={<Link to="/admin/ai/rules" />}>
                {t('agentRules.above.link')}
              </TextLink>
            </>
          )}
        </NoticeBody>
      </NoticeText>
    </Notice>
  );
}
