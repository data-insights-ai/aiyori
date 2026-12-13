// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

/** The actions of the feature's dialogs, in the dialog's own
 * `DialogFooter` so it pins them: cancel, and submit labelled label. */
export function SaveActions({
  label,
  pending,
  onClose,
}: {
  label: string;
  pending: boolean;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  return (
    <>
      <Button variant="secondary" onClick={onClose}>
        {t('memory.dialog.cancel')}
      </Button>
      <Button type="submit" loading={pending}>
        {label}
      </Button>
    </>
  );
}
