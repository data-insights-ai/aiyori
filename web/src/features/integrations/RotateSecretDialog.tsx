// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { ConfirmDialog } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

/** The confirmation before a signing secret is replaced: every kind of
 * integration asks the same, since the old secret stops working at once. */
export function RotateSecretDialog({
  open,
  name,
  body,
  busy,
  onConfirm,
  onClose,
}: {
  open: boolean;
  name: string;
  /** What else stops working; the default is the signing secret alone. */
  body?: string | undefined;
  busy: boolean;
  onConfirm: () => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  return (
    <ConfirmDialog
      open={open}
      title={t('integrations.rotateTitle', { name })}
      body={body ?? t('integrations.rotateBody')}
      confirmLabel={t('integrations.rotateConfirm')}
      cancelLabel={t('integrations.cancel')}
      busy={busy}
      onConfirm={onConfirm}
      onClose={onClose}
    />
  );
}
