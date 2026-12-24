// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { TextField } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../ui/ErrorText';
import { FormDialog } from '../../ui/page/dialogs';

/** A document's title, for a new one and to rename it. */
export function TitleDialog({
  title,
  lede,
  submitLabel,
  initial = '',
  pending,
  error,
  onSubmit,
  onClose,
}: {
  title: string;
  lede?: string;
  submitLabel: string;
  initial?: string;
  pending: boolean;
  error: Error | null;
  onSubmit: (title: string) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const [value, setValue] = useState(initial);
  return (
    <FormDialog
      title={title}
      lede={lede}
      submitLabel={submitLabel}
      pending={pending}
      canSubmit={value.trim() !== ''}
      onSubmit={() => {
        onSubmit(value.trim());
      }}
      onClose={onClose}
    >
      <TextField
        id={`${id}-title`}
        label={t('documents.title')}
        value={value}
        required
        maxLength={200}
        onChange={(event) => {
          setValue(event.target.value);
        }}
      />
      <ErrorText error={error} />
    </FormDialog>
  );
}
