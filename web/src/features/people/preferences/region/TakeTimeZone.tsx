// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useEffect } from 'react';

import { quietChange } from '../../../../ui/failedChanges';
import { useMe } from '../../../identity';
import { deviceTimeZone, useProfile, useUpdateProfile } from '../..';

/** Gives a profile without a time zone the device's. The frame keeps it
 * mounted on every screen: a phone shows the notices, and with them
 * TimeZoneOffer, on its start screen alone, which someone who opens a
 * link may never see. */
export function TakeTimeZone() {
  const me = useMe().data?.id ?? '';
  const zone = useProfile(me).data?.timeZone;
  const device = deviceTimeZone();
  const { mutate } = useUpdateProfile(quietChange);
  useEffect(() => {
    if (zone === '') mutate({ timeZone: device });
  }, [zone, device, mutate]);
  return null;
}
