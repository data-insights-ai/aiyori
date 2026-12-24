// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { TechnicalDetails } from '@data-insights-ai/ui';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

/** One technical fact about a failure (a request id, an error's message),
 * closed until asked for, to copy and pass on. */
export function FailureDetails({ label, value }: { label: string; value: string }) {
  const { t } = useTranslation();
  return (
    <TechnicalDetails
      id={useId()}
      title={t('ui.failure.detailsTitle')}
      toggleLabel={t('ui.failure.details')}
      copyLabel={(name) => t('ui.failure.copy', { label: name })}
      copiedLabel={t('ui.failure.copied')}
      failedLabel={t('ui.copyFailed')}
      values={[{ key: label, label, value }]}
    />
  );
}
