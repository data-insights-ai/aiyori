// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { pushNeedsHomeScreen } from '../../../app/platform';
import { ErrorText } from '../../../ui/ErrorText';
import { useNotificationSettings } from '../../notify';
import {
  useAddThisBrowser,
  useDeliveryOptions,
  usePush,
  useReceivesPush,
  useSubscriptions,
} from '../delivery';
import { AppBanner, useBanner } from '../hints';
import { pushSupported } from '../browserPush';

/** Whether this browser could get push but does not, and the person has
 * push on or never set up a browser: the case for the prompt. */
function useOffered(hidden: boolean): { publicKey: string; pushOn: boolean } | undefined {
  const options = useDeliveryOptions().data;
  const settings = useNotificationSettings().data;
  const stored = useSubscriptions().data;
  const pushOn = settings?.push ?? false;
  const receives = useReceivesPush(pushOn);
  if (hidden || !options?.push || !settings || !stored || receives) return undefined;
  if (!pushOn && stored.length > 0) return undefined;
  return { publicKey: options.publicKey ?? '', pushOn };
}

/**
 * At the top of the start screen on a device whose browser can take push
 * and does not get it yet (a new laptop, a fresh Home Screen app): the
 * app banner, to turn it on here. The browser asks for permission only
 * after the tap, as iOS requires; then this browser subscribes through the
 * same path as the notification settings (useAddThisBrowser), and push is
 * turned on if it was off. Safari on iPhone and iPad outside the Home
 * Screen gets HomeScreenNotice instead. Whichever way it goes, focus moves
 * to the page.
 */
export function PushPrompt() {
  const { t } = useTranslation();
  const banner = useBanner(
    'push',
    () => pushSupported() && !pushNeedsHomeScreen() && Notification.permission !== 'denied',
  );
  const offered = useOffered(banner.hidden);
  const add = useAddThisBrowser(offered?.publicKey ?? '');
  const push = usePush();
  if (!offered) return null;
  return (
    <AppBanner
      banner={banner}
      title={t('notify.pushPrompt.title')}
      body={add.data === null ? t('notify.push.denied') : t('notify.pushPrompt.body')}
      error={<ErrorText error={add.error ?? push.error} />}
      action={
        <Button
          size="sm"
          loading={add.isPending || push.isPending}
          onClick={() => {
            const main = banner.page();
            add.mutate(undefined, {
              onSuccess: (stored) => {
                // A refusal (null) stays, to say so.
                if (!stored) return;
                if (offered.pushOn) banner.away(main);
                else
                  push.mutate(true, {
                    onSuccess: () => {
                      banner.away(main);
                    },
                  });
              },
            });
          }}
        >
          {t('notify.pushPrompt.turnOn')}
        </Button>
      }
    />
  );
}
