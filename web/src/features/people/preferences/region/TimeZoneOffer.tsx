// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Notice,
  NoticeAction,
  NoticeBody,
  NoticeIcon,
  NoticeText,
  NoticeTitle,
} from '@data-insights-ai/ui';
import { Globe } from 'lucide-react';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useMe } from '../../../identity';
import { deviceTimeZone, useProfile, useUpdateProfile } from '../..';

const key = 'aiyori.timeZoneOffer';

function declined(): string | null {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}

function decline(difference: string) {
  try {
    localStorage.setItem(key, difference);
  } catch {
    // Without storage the offer comes back on the next load.
  }
}

/**
 * Times show in the profile's time zone. A profile without one takes the
 * device's at once; when the device is in another zone than the profile
 * (a trip, a move), a notice offers to switch, once per difference: "Keep"
 * is remembered on this device until the zones differ otherwise.
 */
export function TimeZoneOffer() {
  const { t } = useTranslation();
  const me = useMe().data?.id ?? '';
  const profile = useProfile(me).data;
  const update = useUpdateProfile();
  const device = deviceTimeZone();
  const [kept, setKept] = useState(declined);
  const zone = profile?.timeZone;
  const { mutate } = update;
  useEffect(() => {
    if (zone === '') mutate({ timeZone: device });
  }, [zone, device, mutate]);
  const difference = `${zone ?? ''}>${device}`;
  if (!zone || zone === device || kept === difference) return null;
  const names = {
    device: device.replaceAll('_', ' '),
    profile: zone.replaceAll('_', ' '),
  };
  return (
    <section aria-label={t('profile.zone.title', names)}>
      <Notice tone="neutral">
        <NoticeIcon>
          <Globe />
        </NoticeIcon>
        <NoticeText>
          <NoticeTitle>{t('profile.zone.title', names)}</NoticeTitle>
          <NoticeBody>{t('profile.zone.body', names)}</NoticeBody>
        </NoticeText>
        <NoticeAction>
          <Button
            variant="secondary"
            loading={update.isPending}
            onClick={() => {
              update.mutate({ timeZone: device });
            }}
          >
            {t('profile.zone.switch', names)}
          </Button>
          <Button
            variant="ghost"
            onClick={() => {
              decline(difference);
              setKept(difference);
            }}
          >
            {t('profile.zone.keep', names)}
          </Button>
        </NoticeAction>
      </Notice>
    </section>
  );
}
