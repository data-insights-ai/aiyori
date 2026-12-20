// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { StatusPill } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

/** "Guest" beside a person from outside the organization (docs/explanation/guests.md), in
 * member lists, profiles and the mention list; nothing for anyone else. */
export function GuestBadge({ guest }: { guest: boolean | undefined }) {
  const { t } = useTranslation();
  if (!guest) return null;
  return <StatusPill tone="neutral">{t('identity.role.guest')}</StatusPill>;
}
