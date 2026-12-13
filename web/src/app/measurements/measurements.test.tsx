// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { act, render, screen } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { Toasts } from '@data-insights-ai/ui';

import { AppVersion } from '../release/AppVersion';
import { createQueryClient } from '../queryClient';
import { iosVersion, ScreenMeasurements } from './ScreenMeasurements';
import { toggleMeasurements } from './measurementsSwitch';
import { updateStore } from '../../worker/register';

// The screen measurements for a layout bug on the device itself: five
// taps on the version line in the You tab turn them on or off.

afterEach(() => {
  localStorage.clear();
  updateStore.set(null);
});

function renderYouVersion() {
  render(
    <QueryClientProvider client={createQueryClient()}>
      <Toasts dismissLabel="Dismiss" />
      <AppVersion className="app-version" measures />
      <ScreenMeasurements />
    </QueryClientProvider>,
  );
}

const readout = () => screen.queryByRole('region', { name: 'Screen measurements' });

test('five taps on the version turn the measurements on, five more off, kept on the device', async () => {
  renderYouVersion();
  const version = await screen.findByText('Aiyori mock');
  for (let i = 0; i < 4; i++) await userEvent.click(version);
  expect(readout()).not.toBeInTheDocument();
  await userEvent.click(version);
  expect(readout()).toHaveTextContent(/inner \d+/);
  expect(readout()).toHaveTextContent('data-keyboard false');
  expect(await screen.findByText(/Screen measurements on/)).toBeVisible();
  expect(localStorage.getItem('aiyori.screenMeasurements')).toBe('on');

  for (let i = 0; i < 5; i++) await userEvent.click(version);
  expect(readout()).not.toBeInTheDocument();
  expect(await screen.findByText('Screen measurements off.')).toBeVisible();
  expect(localStorage.getItem('aiyori.screenMeasurements')).toBeNull();
});

test('in the You tab a waiting version is a button, and taps on it do not count', async () => {
  // A version waiting in a worker: a tap asks it to take over (no reload
  // of the test's page), and the worker counts the taps.
  const postMessage = vi.fn();
  updateStore.set({ postMessage } as unknown as ServiceWorker);
  render(
    <QueryClientProvider client={createQueryClient()}>
      <AppVersion className="app-version" measures reloadButton />
      <ScreenMeasurements />
    </QueryClientProvider>,
  );
  const reload = await screen.findByRole('button', { name: 'Load the new version' });
  expect(reload).toHaveClass('di-btn');
  for (let i = 0; i < 5; i++) await userEvent.click(reload);
  expect(postMessage).toHaveBeenCalledTimes(5);
  expect(readout()).not.toBeInTheDocument();
});

test('a version line elsewhere does not count taps', async () => {
  render(
    <QueryClientProvider client={createQueryClient()}>
      <AppVersion className="app-version" />
      <ScreenMeasurements />
    </QueryClientProvider>,
  );
  const version = await screen.findByText('Aiyori mock');
  for (let i = 0; i < 5; i++) await userEvent.click(version);
  expect(readout()).not.toBeInTheDocument();
});

test('turned on before, they show at once', () => {
  act(() => {
    toggleMeasurements();
  });
  render(<ScreenMeasurements />);
  expect(readout()).toBeInTheDocument();
});

test('reads the iOS version from the browser', () => {
  expect(
    iosVersion(
      'Mozilla/5.0 (iPhone; CPU iPhone OS 18_1_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1',
    ),
  ).toBe('18.1.1');
  expect(iosVersion('Mozilla/5.0 (X11; Linux x86_64)')).toBe('–');
});
