// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { act, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { lazy } from 'react';

import { installFeatures } from '../features/slots';
import { server } from '../mocks/server';
import { updateStore } from '../worker/register';
import { updateMessage } from '../worker/rules';
import { features } from './features';
import { renderApp } from './testing';

const failed = 'This part could not be shown';

beforeEach(() => {
  // The boundary reports what it caught; the test expects it.
  vi.spyOn(console, 'error').mockImplementation(() => undefined);
});

afterEach(() => {
  vi.restoreAllMocks();
  installFeatures(features);
});

/** The new version takes over by the dialog, which lives outside every
 * boundary. */
async function updateStillOffered() {
  const next = Object.assign(new EventTarget(), { state: 'installed', postMessage: vi.fn() });
  act(() => {
    updateStore.set(next as unknown as ServiceWorker);
  });
  const dialog = await screen.findByRole('dialog', { name: 'New version available' });
  await userEvent.click(within(dialog).getByRole('button', { name: 'Reload now' }));
  expect(next.postMessage).toHaveBeenCalledWith({ type: updateMessage });
}

test('a page that cannot read the server shows its fallback in the shell, which stays usable', async () => {
  // The inbox of a newer server, as v0.1.33's page met v0.1.34's API.
  server.use(http.get('*/api/v1/inbox', () => HttpResponse.json({})));
  renderApp('/');
  const fallbacks = await screen.findAllByRole('alert');
  expect(fallbacks.some((f) => f.textContent.includes(failed))).toBe(true);
  expect(console.error).toHaveBeenCalled();
  // In the page's place; the bell, with no room for it, is gone. The
  // message stays in the details, closed until asked for.
  expect(screen.getByRole('button', { name: 'Details' })).toHaveAttribute('aria-expanded', 'false');
  expect(screen.queryByRole('button', { name: /^Activity/ })).not.toBeInTheDocument();

  const nav = screen.getByRole('navigation', { name: 'Workspace' });
  await userEvent.click(within(nav).getByRole('link', { name: 'Settings' }));
  expect(await screen.findByRole('heading', { name: 'Settings', level: 1 })).toBeVisible();
  await updateStillOffered();
});

test('a part whose chunk has not loaded leaves the page and the shell', async () => {
  // Offline, or a release deployed in between: preloadSlots did not get it.
  const Waiting = lazy(() => new Promise<never>(() => undefined));
  installFeatures([...features, { notices: [Waiting] }]);
  renderApp('/settings');
  expect(
    await screen.findByRole('heading', { name: 'Settings', level: 1, hidden: true }),
  ).toBeVisible();
  expect(screen.getByRole('navigation', { name: 'Workspace' })).toBeVisible();
});

test('a part a feature plugs in that fails leaves the page and the shell', async () => {
  const Broken = () => {
    throw new Error('the notice broke');
  };
  installFeatures([...features, { notices: [Broken] }]);
  renderApp('/settings');
  expect(await screen.findByRole('heading', { name: 'Settings', level: 1 })).toBeVisible();
  const fallback = await screen.findByRole('alert');
  expect(fallback).toHaveTextContent(failed);
  expect(within(fallback).getByRole('button', { name: 'Reload' })).toBeEnabled();
  expect(screen.getByRole('navigation', { name: 'Workspace' })).toBeVisible();
  await updateStillOffered();
});
