// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// What notify adds to the app shell (src/app/shell/Shell.tsx).
import { AppShellBarKeep, Toasts } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { DndMenu } from '../availability';
import { NotificationBell } from './NotificationBell';
import { useAppBadge } from './inboxItems';
import { useAlerts } from './useAlerts';
import { usePhoneLayout } from '../../../ui/media';

/** The bar's pause menu and bell, the bell kept when the bar is narrow. */
export function NotifyBarItems({ me }: { me: string }) {
  return (
    <>
      <DndMenu />
      <AppShellBarKeep>
        <NotificationBell me={me} />
      </AppShellBarKeep>
    </>
  );
}

/** The number on the installed app's icon. A part of its own, so that alerts
 * still come where it fails. */
export function AppBadge({ me }: { me: string }) {
  useAppBadge(me);
  return null;
}

/** Toasts and browser alerts for what arrives while the tab is open, and the
 * renewal of this browser's push subscription. It stays out of the bar,
 * which may render its items twice. */
export function NotifyAlerts({ me }: { me: string }) {
  const { t } = useTranslation();
  useAlerts(me);
  const phone = usePhoneLayout();
  // On a phone the composer and its Send are at the bottom; a receipt
  // stands at the top. At a desk it stands above the composer, which
  // carries data-toasts-above.
  return <Toasts dismissLabel={t('notify.dismiss')} placement={phone ? 'top' : 'bottom'} />;
}
