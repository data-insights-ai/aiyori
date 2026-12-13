// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider, onlineManager } from '@tanstack/react-query';
import { act, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import { http } from '../../mocks/http';
import { server } from '../../mocks/server';
import { mockRealtime } from '../../mocks/realtime';
import { connectionTopic } from '../../realtime/contract';
import { updateStore } from '../../worker/register';
import { UpdateDialog } from '../../worker/WorkerNotices';
import { createQueryClient } from '../queryClient';
import { AppVersion } from './AppVersion';
import { RequiredUpdate } from './RequiredUpdate';
import { ServerRelease } from './ServerRelease';

function renderVersion() {
  render(
    <QueryClientProvider client={createQueryClient()}>
      <UpdateDialog />
      <RequiredUpdate />
      <ServerRelease />
      <AppVersion className="app-version" />
    </QueryClientProvider>,
  );
}

/** The server answers /health with `version`; `asked` counts the requests. */
function serverRuns(version: string) {
  const asked = { count: 0 };
  server.use(
    http.get('/health', ({ response }) => {
      asked.count++;
      return response(200).json({ status: 'ok', version });
    }),
  );
  return asked;
}

test('shows the release the server runs', async () => {
  renderVersion();
  expect(await screen.findByText('Aiyori mock')).toBeVisible();
  expect(screen.queryByText(/This page runs/)).not.toBeInTheDocument();
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
});

test('a page of the same release says only its version', async () => {
  vi.stubEnv('VITE_AIYORI_VERSION', 'v0.1.9');
  serverRuns('v0.1.9');
  renderVersion();
  expect(await screen.findByText('Aiyori v0.1.9')).toBeVisible();
  expect(screen.queryByText(/This page runs/)).not.toBeInTheDocument();
  expect(updateStore.get()).toBeNull();
});

test('a page behind the server says which it runs and offers the reload, later beside it', async () => {
  vi.stubEnv('VITE_AIYORI_VERSION', 'v0.1.8');
  serverRuns('v0.1.9');
  renderVersion();
  expect(await screen.findByText('Aiyori v0.1.9')).toBeVisible();
  expect(screen.getByText('This page runs v0.1.8')).toBeVisible();
  // Tests have no worker, so a plain reload loads the new build.
  const dialog = await screen.findByRole('dialog', { name: 'New version available' });
  await userEvent.click(within(dialog).getByRole('button', { name: 'Later' }));
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Load the new version' })).toBeVisible();
});

/** A page of v0.1.8 on a server of v0.1.8, whose server then runs
 * v0.1.9; `again` is what has the page ask once more. */
async function serverUpdatedUntil(again: () => void) {
  vi.stubEnv('VITE_AIYORI_VERSION', 'v0.1.8');
  serverRuns('v0.1.8');
  renderVersion();
  expect(await screen.findByText('Aiyori v0.1.8')).toBeVisible();
  serverRuns('v0.1.9');
  act(again);
}

test('a connection that returns asks the server again', async () => {
  await serverUpdatedUntil(() => {
    onlineManager.setOnline(false);
    onlineManager.setOnline(true);
  });
  expect(await screen.findByText('Aiyori v0.1.9')).toBeVisible();
});

test('the page asks once as it opens, and once when realtime connects again after a loss', async () => {
  const asked = serverRuns('mock');
  renderVersion();
  expect(await screen.findByText('Aiyori mock')).toBeVisible();
  expect(asked.count).toBe(1);
  // Focus and visibility come together as the window returns.
  act(() => {
    window.dispatchEvent(new Event('focus'));
    document.dispatchEvent(new Event('visibilitychange'));
    mockRealtime.emit(connectionTopic, { type: 'connection.opened', connectionId: 'again' });
  });
  await vi.waitFor(() => {
    expect(asked.count).toBe(2);
  });
});

test('coming back to the page asks the server again, so an open page learns of a release', async () => {
  await serverUpdatedUntil(() => {
    document.dispatchEvent(new Event('visibilitychange'));
  });
  expect(await screen.findByText('Aiyori v0.1.9')).toBeVisible();
  expect(screen.getByRole('dialog', { name: 'New version available' })).toBeVisible();
});

test('without an answer from the server it shows the page’s release', async () => {
  vi.stubEnv('VITE_AIYORI_VERSION', 'v0.1.8');
  server.use(
    http.get('/health', ({ response }) =>
      response('default').json(
        { type: 'about:blank', title: 'Unavailable', status: 503 },
        {
          status: 503,
        },
      ),
    ),
  );
  renderVersion();
  expect(await screen.findByText('Aiyori v0.1.8')).toBeVisible();
});
