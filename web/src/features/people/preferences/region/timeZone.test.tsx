// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { api } from '../../../../api/client';
import { renderChat } from '../../../chat/testing';
import { TakeTimeZone } from './TakeTimeZone';
import { TimeZoneOffer } from './TimeZoneOffer';
import { useTimeZone } from '../..';
import { zoned } from '../../../../ui/when';

const winter = new Date('2026-01-15T12:00:00Z');
const summer = new Date('2026-07-15T12:00:00Z');

/** Two instants as the person reads them, one in winter, one in summer. */
function Clock() {
  const zone = zoned(useTimeZone());
  const at = (d: Date) => d.toLocaleTimeString('en-GB', { ...zone, timeStyle: 'short' });
  return (
    <>
      <TakeTimeZone />
      <TimeZoneOffer />
      <p>{`winter ${at(winter)}, summer ${at(summer)}`}</p>
    </>
  );
}

function deviceIn(zone: string) {
  const real = new Intl.DateTimeFormat().resolvedOptions();
  vi.spyOn(Intl.DateTimeFormat.prototype, 'resolvedOptions').mockReturnValue({
    ...real,
    timeZone: zone,
  });
}

afterEach(() => {
  vi.restoreAllMocks();
});

test('times follow the profile’s zone, its daylight saving time, and a change of it', async () => {
  deviceIn('Europe/Vienna');
  await api.PATCH('/me/profile', { body: { timeZone: 'Europe/Vienna' } });
  renderChat('/clock', [{ path: '/clock', component: Clock }]);
  expect(await screen.findByText('winter 13:00, summer 14:00')).toBeInTheDocument();
  await api.PATCH('/me/profile', { body: { timeZone: 'America/New_York' } });
  // The offer to follow the device switches the profile back.
  const offer = await screen.findByRole('region', { name: 'This device is in Europe/Vienna' });
  expect(screen.getByText('winter 07:00, summer 08:00')).toBeInTheDocument();
  await userEvent.click(within(offer).getByRole('button', { name: 'Use Europe/Vienna' }));
  expect(await screen.findByText('winter 13:00, summer 14:00')).toBeInTheDocument();
  await waitFor(() => {
    expect(screen.queryByRole('region', { name: /This device is in/ })).toBeNull();
  });
});

test('a new profile takes the device’s zone', async () => {
  deviceIn('Asia/Tokyo');
  await api.PATCH('/me/profile', { body: { timeZone: '' } });
  renderChat('/clock', [{ path: '/clock', component: Clock }]);
  expect(await screen.findByText('winter 21:00, summer 21:00')).toBeInTheDocument();
  await waitFor(async () => {
    const me = (await api.GET('/me')).data?.id ?? '';
    const profile = await api.GET('/users/{userId}/profile', { params: { path: { userId: me } } });
    expect(profile.data?.timeZone).toBe('Asia/Tokyo');
  });
});

test('keeping the profile’s zone is asked once per difference', async () => {
  deviceIn('Asia/Tokyo');
  await api.PATCH('/me/profile', { body: { timeZone: 'Europe/Vienna' } });
  renderChat('/clock', [{ path: '/clock', component: Clock }]);
  const offer = await screen.findByRole('region', { name: 'This device is in Asia/Tokyo' });
  await userEvent.click(within(offer).getByRole('button', { name: 'Keep Europe/Vienna' }));
  expect(screen.queryByRole('region', { name: /This device is in/ })).toBeNull();
  expect(localStorage.getItem('aiyori.timeZoneOffer')).toBe('Europe/Vienna>Asia/Tokyo');
});
