// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { TextArea } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { FormDialog } from '../../ui/page/dialogs';
import { ErrorText } from '../../ui/ErrorText';

/** The most a reason takes, as the contract does. */
export const maxReason = 1000;

/**
 * Asks why before a step of a hold (release it, export it, download the
 * export, change the settings): every step needs a reason, which the
 * audit log records with it.
 */
export function ReasonDialog({
  title,
  lede,
  submitLabel,
  pending,
  error,
  onSubmit,
  onClose,
}: {
  title: string;
  lede?: string;
  submitLabel: string;
  pending: boolean;
  error: Error | null;
  onSubmit: (reason: string) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const [reason, setReason] = useState('');
  return (
    <FormDialog
      eyebrow={t('holds.title')}
      title={title}
      lede={lede}
      submitLabel={submitLabel}
      pending={pending}
      canSubmit={reason.trim() !== ''}
      onSubmit={() => {
        onSubmit(reason.trim());
      }}
      onClose={onClose}
    >
      <TextArea
        id={`${id}-reason`}
        label={t('holds.reason')}
        hint={t('holds.reasonHint')}
        value={reason}
        maxLength={maxReason}
        required
        onChange={(event) => {
          setReason(event.target.value);
        }}
      />
      <ErrorText error={error} invalid={t('holds.invalid')} conflict={t('holds.conflict')} />
    </FormDialog>
  );
}
