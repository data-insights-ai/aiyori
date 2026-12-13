// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import { http } from '../../mocks/http';
import { server } from '../../mocks/server';
import { requiredStore } from '../../worker/register';
import { UpdateDialog } from '../../worker/WorkerNotices';
import { createQueryClient } from '../queryClient';
import { noteReload, reloadTried } from './release';
import { RequiredUpdate } from './RequiredUpdate';
import { ServerRelease } from './ServerRelease';

function serverRuns(version: string) {
  server.use(http.get('/health', ({ response }) => response(200).json({ status: 'ok', version })));
}

/** A page of `loaded` on a server of `running`, as the app mounts the
 * watcher and both update dialogs; `reload` stands in for reloadLatest. */
async function required(loaded: string, running: string) {
  vi.stubEnv('VITE_AIYORI_VERSION', loaded);
  serverRuns(running);
  const reload = vi.fn(() => Promise.resolve());
  render(
    <QueryClientProvider client={createQueryClient()}>
      <UpdateDialog />
      <RequiredUpdate reload={reload} />
      <ServerRelease />
    </QueryClientProvider>,
  );
  const dialog = await screen.findByRole('alertdialog', { name: 'Update required' });
  return { dialog, reload };
}

test('a breaking release requires the reload: one button, no Later, Escape keeps it', async () => {
  const { dialog, reload } = await required('v0.1.9', 'v0.2.0');
  expect(within(dialog).getAllByRole('button')).toHaveLength(1);
  expect(within(dialog).getByText(/Aiyori has been updated/)).toBeVisible();
  await userEvent.keyboard('{Escape}{Escape}');
  expect(screen.getByRole('alertdialog', { name: 'Update required' })).toBeVisible();
  expect(reload).not.toHaveBeenCalled();
});

test('Reload asks the server again, notes the try and goes through reloadLatest', async () => {
  const { dialog, reload } = await required('v0.1.9', 'v0.2.0');
  await userEvent.click(within(dialog).getByRole('button', { name: 'Reload now' }));
  expect(reload).toHaveBeenCalledOnce();
  expect(reloadTried('v0.2.0', 'v0.1.9')).toBe(true);
});

test('a server that fits again by the time of the press closes the dialog without a reload', async () => {
  const { dialog, reload } = await required('v0.1.9', 'v0.2.0');
  serverRuns('v0.1.9');
  await userEvent.click(within(dialog).getByRole('button', { name: 'Reload now' }));
  expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
  expect(requiredStore.get()).toBe(false);
  expect(reload).not.toHaveBeenCalled();
});

test('the same build back after a reload says the new version is not there yet, and still reloads', async () => {
  noteReload('v0.2.0', 'v0.1.9');
  const { dialog, reload } = await required('v0.1.9', 'v0.2.0');
  expect(within(dialog).getByText(/not available yet/)).toBeVisible();
  await userEvent.click(within(dialog).getByRole('button', { name: 'Reload now' }));
  expect(reload).toHaveBeenCalledOnce();
});

test('a server older than the page is being updated, not updated', async () => {
  const { dialog } = await required('v0.2.0', 'v0.1.34');
  expect(within(dialog).getByText(/is being updated/)).toBeVisible();
  expect(within(dialog).queryByText(/has been updated/)).not.toBeInTheDocument();
});

test('a patch keeps the offer with Later', async () => {
  vi.stubEnv('VITE_AIYORI_VERSION', 'v0.1.9');
  serverRuns('v0.1.10');
  render(
    <QueryClientProvider client={createQueryClient()}>
      <UpdateDialog />
      <RequiredUpdate />
      <ServerRelease />
    </QueryClientProvider>,
  );
  const dialog = await screen.findByRole('dialog', { name: 'New version available' });
  expect(within(dialog).getByRole('button', { name: 'Later' })).toBeVisible();
});

test('the dialog says typed text will be lost, only when there is some', async () => {
  const composer = document.createElement('div');
  composer.setAttribute('contenteditable', 'true');
  composer.textContent = 'half a message';
  document.body.append(composer);
  const { dialog } = await required('v0.1.9', 'v0.2.0');
  expect(within(dialog).getByText(/Other text you typed on this page will be lost/)).toBeVisible();
  composer.remove();
});

test('without typed text the dialog says nothing of it', async () => {
  const { dialog } = await required('v0.1.9', 'v0.2.0');
  expect(within(dialog).queryByText(/will be lost/)).not.toBeInTheDocument();
});
