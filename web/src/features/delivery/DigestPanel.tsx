// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Panel, Select, Stack, Switch } from '@data-insights-ai/ui';
import { useEffect, useId, useRef } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../ui/ErrorText';
import { zoned } from '../../ui/when';
import { type DigestChoice, useConfirmDigest, useDeliveryOptions, useDigest } from './delivery';
import type { NotificationSettings } from '../notify';

const hours = Array.from({ length: 24 }, (_, h) => h);
const defaultHour = 8;
const tokenMark = '#digest=';
const intervals: DigestChoice['missed'][] = ['off', 'fifteenMinutes', 'hourly'];

/** The email digest: the daily mail at an hour, the mail of mentions and
 * direct messages left unread, and whether the address is confirmed. The
 * confirmation mail links here with its token after #, which never
 * reaches a server log; the page hands it to the API. */
export function DigestPanel({ settings }: { settings: NotificationSettings }) {
  const { t } = useTranslation();
  const id = useId();
  const options = useDeliveryOptions().data;
  const digest = useDigest();
  const confirm = useConfirmToken();
  const state = settings.digest;
  const current: DigestChoice = {
    hour: state.enabled ? (state.hour ?? defaultHour) : undefined,
    missed: state.missed ?? 'off',
  };
  const change = (next: Partial<DigestChoice>) => {
    digest.mutate({ ...current, ...next });
  };
  const on = current.hour !== undefined || current.missed !== 'off';
  if (options && !options.mail)
    return (
      <Panel title={t('notify.digest.title')} heading={3}>
        <p>{t('notify.digest.unavailable')}</p>
      </Panel>
    );
  return (
    <Panel title={t('notify.digest.title')} heading={3}>
      <Stack>
        <Switch
          id={`${id}-digest`}
          on={state.enabled}
          onToggle={(daily) => {
            change({ hour: daily ? (state.hour ?? defaultHour) : undefined });
          }}
          title={t('notify.digest.switch')}
          description={t('notify.digest.hint', { zone: settings.timeZone })}
          layout="row"
          disabled={digest.isPending}
        />
        {state.enabled && (
          <Select
            id={`${id}-hour`}
            label={t('notify.digest.hour')}
            value={String(current.hour)}
            onChange={(event) => {
              change({ hour: Number(event.target.value) });
            }}
          >
            {hours.map((h) => (
              <option key={h} value={h}>
                {`${String(h).padStart(2, '0')}:00`}
              </option>
            ))}
          </Select>
        )}
        <Select
          id={`${id}-missed`}
          label={t('notify.digest.missed')}
          hint={t('notify.digest.missedHint')}
          value={current.missed}
          disabled={digest.isPending}
          onChange={(event) => {
            change({ missed: event.target.value as DigestChoice['missed'] });
          }}
        >
          {intervals.map((i) => (
            <option key={i} value={i}>
              {t(`notify.digest.interval.${i}`)}
            </option>
          ))}
        </Select>
        {on && (
          <p role="status">
            <AddressStatus state={state} zone={settings.timeZone} />
          </p>
        )}
        <ErrorText error={digest.error ?? confirm.error} />
      </Stack>
    </Panel>
  );
}

/** Whether mail reaches the person's address: confirmed, waiting for the
 * link, or refused by the mail server, and since when. */
function AddressStatus({ state, zone }: { state: NotificationSettings['digest']; zone: string }) {
  const { t, i18n } = useTranslation();
  if (state.refusedAt === undefined)
    return state.confirmed ? t('notify.digest.confirmed') : t('notify.digest.pending');
  const date = new Date(state.refusedAt).toLocaleDateString(i18n.language, zoned(zone));
  return state.confirmed
    ? t('notify.digest.refused', { date })
    : t('notify.digest.refusedLink', { date });
}

/** Confirms the address with the token in the page's fragment, once, and
 * removes it from the address bar. */
function useConfirmToken() {
  const confirm = useConfirmDigest();
  const sent = useRef(false);
  useEffect(() => {
    const hash = window.location.hash;
    if (sent.current || !hash.startsWith(tokenMark)) return;
    sent.current = true;
    window.history.replaceState(null, '', window.location.pathname + window.location.search);
    confirm.mutate(decodeURIComponent(hash.slice(tokenMark.length)));
  }, [confirm]);
  return confirm;
}
