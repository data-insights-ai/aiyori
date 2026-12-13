// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Notice, NoticeTitle } from '@data-insights-ai/ui';
import { useEffect } from 'react';
import { useTranslation } from 'react-i18next';

/** Says that a linked message cannot be shown (gone, elsewhere, or too far
 * back) and moves focus to the channel's heading, so the reader is not
 * left in a feed that does not show what they opened. The words are
 * search's, which links here too. The heading may come after the
 * notice, once the channel has loaded (`headed`). */
export function TargetLost({ headed }: { headed: boolean }) {
  const { t } = useTranslation();
  useEffect(() => {
    if (headed) document.getElementById('channel-title')?.focus();
  }, [headed]);
  return (
    <div role="status">
      <Notice variant="line" tone="warn">
        <NoticeTitle>{t('search.gone')}</NoticeTitle>
      </Notice>
    </div>
  );
}
