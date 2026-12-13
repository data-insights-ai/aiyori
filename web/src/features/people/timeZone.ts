// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMe } from '../identity';
import { useProfile } from './queries';

/** The time zone this device is set to: "Europe/Vienna". */
export function deviceTimeZone(): string {
  return Intl.DateTimeFormat().resolvedOptions().timeZone;
}

/** The time zone the person reads times in: their profile's, else, until
 * it is known or while it is empty, the device's. */
export function useTimeZone(): string {
  const me = useMe().data?.id ?? '';
  const zone = useProfile(me).data?.timeZone ?? '';
  return zone === '' ? deviceTimeZone() : zone;
}
