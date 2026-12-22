// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Notice, NoticeTitle } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../ui/ErrorText';
import { saysError } from '../../ui/failedChanges';
import { ConnectorRefused } from './connectorQueries';

/** What went wrong with a connector, by the reason the server named. */
export function ConnectorError({ error }: { error: Error | null }) {
  const { t } = useTranslation();
  saysError(error);
  if (error instanceof ConnectorRefused)
    return (
      <Notice tone="danger" variant="line">
        <NoticeTitle>{t(`connectors.problem.${error.reason}`)}</NoticeTitle>
      </Notice>
    );
  return <ErrorText error={error} conflict={t('connectors.conflict')} />;
}
