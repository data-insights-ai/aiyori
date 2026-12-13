// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { StatusPill } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

/** Marks an end-to-end encrypted channel in its header, to the eye: the
 * header's lock names it for a screen reader (and on a phone, where only
 * the lock is shown). */
export function LockMark({ channel }: { channel: { encrypted?: boolean } }) {
  const { t } = useTranslation();
  if (!channel.encrypted) return null;
  return (
    <span aria-hidden>
      <StatusPill tone="ok">{t('encryption.channel.mark')}</StatusPill>
    </span>
  );
}
