// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { createQueryClient } from '../../../app/queryClient';
import { http } from '../../../mocks/http';
import { problem, signInAgain } from '../../../mocks/problem';
import { server } from '../../../mocks/server';
import { resetIdentityMock } from '../mocks/identity';
import { openNew, openRecord } from '../../../test/dialogs';
import { createServiceAccount } from '../serviceaccounts/testing';
import { renderPage as renderAgentsPage } from '../../chat/testing';
import { AgentsAdminPage } from '../../invocations/admin';
import { ConfirmItsYouDialog } from '../confirm/ConfirmItsYouDialog';
import { ceremonies } from '../webauthn';
import { ApiKeysPage } from './ApiKeysPage';

const passkey = { getPasskey: vi.fn() };
Object.assign(ceremonies, passkey);

function renderPage(page: () => React.ReactNode) {
  resetIdentityMock(true);
  render(<QueryClientProvider client={createQueryClient()}>{page()}</QueryClientProvider>);
}

/** Sets one area's control of a new key. */
async function chooseLevel(form: Awaited<ReturnType<typeof openNew>>, area: string, level: string) {
  const control = await form.findByRole('group', { name: area });
  await userEvent.click(within(control).getByRole('radio', { name: level }));
}

/** Creates a key named name with identity:read, limited to the channel a
 * search for find offers as option, and opens it. */
async function createLimitedKey(name: string, find: string, option: RegExp) {
  const form = await openNew('New key');
  await userEvent.type(form.getByLabelText('Name of the key'), name);
  await chooseLevel(form, 'People and accounts', 'Read');
  await userEvent.type(form.getByRole('combobox', { name: 'Only these channels' }), find);
  await userEvent.click(await screen.findByRole('option', { name: option }));
  await userEvent.keyboard('{Escape}');
  await userEvent.click(form.getByRole('button', { name: 'Create key' }));
  await userEvent.click(await form.findByRole('button', { name: 'Done' }));
  return openRecord(name);
}

test('a key is created with chosen scopes, its token shown once, and revoked', async () => {
  renderPage(() => <ApiKeysPage />);
  expect(await screen.findByText('No keys yet')).toBeInTheDocument();
  const form = await openNew('New key');
  await userEvent.type(form.getByLabelText('Name of the key'), 'CI');
  const create = form.getByRole('button', { name: 'Create key' });
  expect(create).toBeDisabled();
  // An admin's key: admin rights per area, but no holds (not compliance).
  expect(form.queryByRole('group', { name: 'Legal holds' })).toBeNull();
  await chooseLevel(form, 'People and accounts', 'Read');
  await chooseLevel(form, 'Channels and messages as an admin', 'Change');
  // The audit log is only read, retention only changed: no level claims more.
  const audit = within(form.getByRole('group', { name: 'Audit log as an admin' }));
  expect(audit.getAllByRole('radio')).toHaveLength(2);
  const retention = within(
    form.getByRole('group', { name: 'Retention and data export as an admin' }),
  );
  expect(retention.getByRole('radio', { name: 'Change' })).toBeInTheDocument();
  await userEvent.click(create);
  expect(await form.findByText(/aiyori_.*_mocksecret/)).toBeInTheDocument();
  await userEvent.click(form.getByRole('button', { name: 'Done' }));
  expect(screen.queryByText(/aiyori_.*_mocksecret/)).not.toBeInTheDocument();

  const key = await openRecord('CI');
  await userEvent.click(key.getByRole('button', { name: 'Revoke CI' }));
  expect(await screen.findByText('No keys yet')).toBeInTheDocument();
});

test('an admin creates a service account and a key for it', async () => {
  renderAgentsPage(AgentsAdminPage);
  const account = await createServiceAccount('Nightly job');
  await userEvent.click(account.getByRole('button', { name: 'New key for Nightly job' }));
  const form = within(await screen.findByRole('dialog', { name: 'New key' }));
  await userEvent.type(form.getByLabelText('Name of the key'), 'prod');
  // A member service account: no admin scope, no holds.
  const start = await form.findByLabelText('Start from, then adjust each area');
  await userEvent.selectOptions(start, 'Act in my conversations');
  expect(
    within(form.getByRole('group', { name: 'Channels and messages' })).getByRole('radio', {
      name: 'Read and change',
    }),
  ).toBeChecked();
  expect(form.queryByRole('button', { name: /Administration/ })).toBeNull();
  // Changing one area makes the starting point custom.
  await chooseLevel(form, 'Notifications', 'No access');
  expect(start).toHaveValue('custom');
  await userEvent.click(form.getByRole('button', { name: 'Create key' }));
  await userEvent.click(await form.findByRole('button', { name: 'Done' }));
  expect(await account.findByRole('heading', { name: 'prod' })).toBeInTheDocument();
});

test('a key limited to a channel shows where it reaches', async () => {
  renderPage(() => <ApiKeysPage />);
  const key = await createLimitedKey('bot', 'gener', /#general/);
  expect(key.getByText('#general')).toBeInTheDocument();
});

test('a key limited to a public channel one is not in finds it on the server and names it', async () => {
  renderPage(() => <ApiKeysPage />);
  const key = await createLimitedKey('reader', 'rand', /#random/);
  expect(await key.findByText('#random')).toBeInTheDocument();
});

test("a service account's key offers only channels the account can use", async () => {
  renderAgentsPage(AgentsAdminPage);
  const account = await createServiceAccount('Robot');
  await userEvent.click(account.getByRole('button', { name: 'New key for Robot' }));
  const form = within(await screen.findByRole('dialog', { name: 'New key' }));
  const picker = form.getByRole('combobox', { name: 'Only these channels' });
  await userEvent.type(picker, 'gener');
  expect(await screen.findByRole('option', { name: /#general/ })).toBeInTheDocument();
  await userEvent.clear(picker);
  // #design is private and the robot is not in it, though the admin is.
  await userEvent.type(picker, 'desig');
  expect(await screen.findByRole('listbox')).toBeInTheDocument();
  expect(screen.queryByRole('option', { name: /#design/ })).not.toBeInTheDocument();
});

test('an admin disables a service account and enables it again', async () => {
  renderAgentsPage(AgentsAdminPage);
  const account = await createServiceAccount('Old bot');
  await userEvent.click(account.getByRole('button', { name: 'Disable Old bot' }));
  expect(await account.findByRole('button', { name: 'Enable Old bot' })).toBeInTheDocument();
  await userEvent.click(account.getByRole('button', { name: 'Enable Old bot' }));
  expect(await account.findByRole('button', { name: 'Disable Old bot' })).toBeInTheDocument();
  await userEvent.click(account.getByRole('button', { name: 'Disable Old bot' }));
  expect(await account.findByRole('button', { name: 'Enable Old bot' })).toBeInTheDocument();
  await userEvent.click(account.getByRole('button', { name: 'Close' }));
  // The list of agents shows it disabled once its dialog closed.
  await waitFor(() => {
    const row = screen.getByRole('button', { name: /^Old bot/ }).closest('.di-record');
    expect(row).toHaveTextContent('Disabled');
  });
});

/** Answers the next key creation, or every one with always, with the
 * refusal of a stale session; counts what the server got. */
function refuseStale(always = false) {
  const got = { keys: 0, confirms: [] as unknown[] };
  server.use(
    http.post('/me/api-keys', ({ response }) => {
      got.keys += 1;
      if (!always && got.keys > 1) return undefined; // the mock's own answer
      return response('default').json(
        signInAgain('this change needs a sign-in within the last 10 minutes'),
        { status: 403 },
      );
    }),
    http.post('/login/options', async ({ request }) => {
      got.confirms.push(await request.clone().json());
      return undefined;
    }),
  );
  return got;
}

async function createReadKey(name: string) {
  const form = await openNew('New key');
  await userEvent.type(form.getByLabelText('Name of the key'), name);
  await chooseLevel(form, 'People and accounts', 'Read');
  await userEvent.click(form.getByRole('button', { name: 'Create key' }));
  return form;
}

test('a key from a stale session asks to confirm it is you, and then is created', async () => {
  renderPage(() => (
    <>
      <ApiKeysPage />
      <ConfirmItsYouDialog />
    </>
  ));
  passkey.getPasskey.mockResolvedValue({ id: 'credential' });
  const got = refuseStale();
  const form = await createReadKey('CI');
  const ask = await screen.findByRole('dialog', { name: "Confirm it's you" });
  await userEvent.click(await within(ask).findByRole('button', { name: 'Use passkey' }));
  expect(await form.findByRole('button', { name: 'Done' })).toBeInTheDocument();
  expect(got.confirms).toEqual([{ confirm: true }]);
  expect(got.keys).toBe(2);
});

test('cancelling the confirmation leaves the new key as it was, unsent', async () => {
  renderPage(() => (
    <>
      <ApiKeysPage />
      <ConfirmItsYouDialog />
    </>
  ));
  passkey.getPasskey.mockClear();
  const got = refuseStale(true);
  const form = await createReadKey('CI');
  const ask = await screen.findByRole('dialog', { name: "Confirm it's you" });
  await userEvent.click(within(ask).getByRole('button', { name: 'Cancel' }));
  await waitFor(() => {
    expect(screen.queryByRole('dialog', { name: "Confirm it's you" })).not.toBeInTheDocument();
  });
  expect(form.getByLabelText('Name of the key')).toHaveValue('CI');
  expect(form.queryByRole('alert')).not.toBeInTheDocument();
  expect(got.keys).toBe(1);
  expect(passkey.getPasskey).not.toHaveBeenCalled();
});

test('a 403 for another reason than a stale session asks nothing', async () => {
  renderPage(() => (
    <>
      <ApiKeysPage />
      <ConfirmItsYouDialog />
    </>
  ));
  server.use(
    http.post('/me/api-keys', ({ response }) =>
      response('default').json(problem(403), { status: 403 }),
    ),
  );
  const form = await createReadKey('CI');
  expect(await form.findByRole('alert')).toBeInTheDocument();
  expect(screen.queryByRole('dialog', { name: "Confirm it's you" })).not.toBeInTheDocument();
});

test('approving assistant calls is granted only knowingly, never by a starting point', async () => {
  renderPage(() => <ApiKeysPage />);
  const form = await openNew('New key');
  await userEvent.selectOptions(
    form.getByLabelText('Start from, then adjust each area'),
    'Everything I can do',
  );
  const group = form.getByRole('group', { name: 'Confirming assistant calls' });
  expect(within(group).getByRole('radio', { name: 'No access' })).toBeChecked();
  expect(group).toHaveAccessibleDescription(/approve what the assistant does for it on its own/);
});
