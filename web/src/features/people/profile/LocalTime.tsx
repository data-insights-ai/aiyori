// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { regional } from '../../../i18n/regional';
import { useClock } from '../preferences';

/** The clock reads again at most this often; a minute is the shown precision. */
const tick = 30_000;

/** What time it is for someone in an IANA time zone, such as "14:05 local
 * time", with the zone's name for those who want it; under a label that
 * says "Local time", the time alone. Nothing for a zone the browser does
 * not know. */
export function LocalTime({
  timeZone,
  labelled = false,
}: {
  timeZone: string;
  labelled?: boolean;
}) {
  const { t, i18n } = useTranslation();
  const clock = useClock();
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    const id = setInterval(() => {
      setNow(new Date());
    }, tick);
    return () => {
      clearInterval(id);
    };
  }, []);
  const time = formatIn(regional(i18n.language), now, { timeZone, ...clock });
  if (!time) return null;
  return (
    <span title={timeZone}>
      {labelled ? time : t('profile.localTime', { time })}{' '}
      <span className="profile-zone">({timeZone.replaceAll('_', ' ')})</span>
    </span>
  );
}

function formatIn(
  language: string,
  at: Date,
  zone: Intl.DateTimeFormatOptions,
): string | undefined {
  try {
    return at.toLocaleTimeString(language, { ...zone, hour: '2-digit', minute: '2-digit' });
  } catch {
    return undefined;
  }
}
