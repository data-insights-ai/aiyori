// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { createQueryClient } from '../../app/queryClient';
import { resetIdentityMock } from '../identity/mocks/identity';
import { mockImportPeople, mockReadImport, resetImportsMock } from './mocks/imports';
import { ImportsPanel } from './ImportsPanel';

function renderPanel() {
  render(
    <QueryClientProvider client={createQueryClient()}>
      <ImportsPanel />
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  resetIdentityMock(true);
  resetImportsMock();
});

/** The one import's row, which opens it. */
const row = () => screen.findByRole('button', { name: /^Export of/ });

/** Opens the one import of the mock, which holds imports. */
async function openImport(imports: Parameters<typeof resetImportsMock>[0]) {
  resetImportsMock(imports);
  renderPanel();
  await userEvent.click(await row());
  return screen.findByRole('dialog', { name: 'Import from Mattermost' });
}

/** Goes on to the people, maps them and imports. */
async function importPeople(dialog: HTMLElement) {
  await userEvent.click(within(dialog).getByRole('button', { name: 'Next: people' }));
  await mapPeople(dialog);
  await userEvent.click(within(dialog).getByRole('button', { name: 'Import' }));
  expect(await screen.findByText('Done')).toBeInTheDocument();
}

test('an admin uploads an export, picks its team, bot and people and sees what it imported', async () => {
  renderPanel();
  await userEvent.click(await screen.findByRole('button', { name: 'Upload an export' }));
  const upload = await screen.findByRole('dialog', { name: 'Upload a Mattermost export' });
  const zip = new File([new Uint8Array([0x50, 0x4b, 0x03, 0x04])], 'export.zip', {
    type: 'application/zip',
  });
  const input = upload.querySelector<HTMLInputElement>('input[type=file]');
  if (!input) throw new Error('no file input');
  await userEvent.upload(input, zip);
  await userEvent.click(within(upload).getByRole('button', { name: 'Upload' }));
  expect(await screen.findByText('Ready')).toBeInTheDocument();

  await userEvent.click(await row());
  const dialog = await screen.findByRole('dialog', { name: 'Import from Mattermost' });
  expect(within(dialog).getByLabelText('Team')).toHaveValue('acme');
  expect(within(dialog).getByText('Nobody gets mail from the import.')).toBeInTheDocument();
  await userEvent.click(within(dialog).getByLabelText('Bring in the bot CI'));
  await importPeople(dialog);

  await userEvent.click(await row());
  const details = await screen.findByRole('dialog', { name: 'Import from Mattermost' });
  const skipped = within(details).getByRole('list', { name: 'Skipped' });
  expect(skipped).toHaveTextContent('Line 13: not valid JSON');
  expect(skipped).toHaveTextContent(
    'Line 21: the mention @devs names nobody imported and stays text',
  );
  expect(within(details).queryByRole('button', { name: 'Import' })).not.toBeInTheDocument();
});

test('an interrupted import goes on with its team', async () => {
  const dialog = await openImport([
    { ...mockReadImport(), state: 'failed', failure: 'interrupted', team: 'acme', linesDone: 9 },
  ]);
  expect(within(dialog).getByText(/The import stopped/)).toBeInTheDocument();
  await goOn(dialog);
});

/** Goes on with a started import, whose team stays. */
async function goOn(dialog: HTMLElement) {
  expect(within(dialog).queryByLabelText('Team')).not.toBeInTheDocument();
  await userEvent.click(within(dialog).getByRole('button', { name: 'Go on' }));
  expect(await screen.findByText('Done')).toBeInTheDocument();
}

test('an import stopped for its people shows them and goes on', async () => {
  const dialog = await openImport([
    { ...mockReadImport(), failure: 'peopleChanged', team: 'acme', linesDone: 9 },
  ]);
  expect(within(dialog).getByText(/accounts of some people changed/)).toBeInTheDocument();
  expect(await within(dialog).findByRole('list', { name: 'People' })).toBeInTheDocument();
  expect(within(dialog).queryByRole('button', { name: 'Back' })).not.toBeInTheDocument();
  await goOn(dialog);
});

test('an admin deletes a read export', async () => {
  const dialog = await openImport([mockReadImport()]);
  await userEvent.click(within(dialog).getByRole('button', { name: 'Delete import' }));
  expect(await screen.findByText('No imports yet')).toBeInTheDocument();
  // The row left with the focus; it moves to the collection's create action.
  await waitFor(() => {
    expect(screen.getByRole('button', { name: 'Upload an export' })).toHaveFocus();
  });
});

/** The People step: Grace goes to Bob's account, found by address, the
 * newcomer is skipped, the one without an address stays skipped and Carla
 * is sent to the account her name matches. */
async function mapPeople(dialog: HTMLElement) {
  const people = within(await within(dialog).findByRole('list', { name: 'People' }));
  const ghost = await people.findByLabelText('Where Ghost goes');
  expect(ghost).toHaveValue('skip');
  expect(people.getByText(/no address · suggested/)).toBeInTheDocument();
  expect(
    people.getByText(/former@old.example.org · suggested · deactivated in Mattermost/),
  ).toBeInTheDocument();
  await userEvent.selectOptions(people.getByLabelText('Where Grace Hopper goes'), 'account');
  const account = people.getByRole('combobox', { name: 'Account for Grace Hopper' });
  await userEvent.type(account, 'bob@');
  await userEvent.click(await screen.findByRole('option', { name: 'Bob <bob@example.org>' }));
  await userEvent.selectOptions(people.getByLabelText('Where Newbie goes'), 'skip');
  await userEvent.click(
    people.getByRole('button', { name: 'Send Carla Reyes to Carla Reyes, whose name matches' }),
  );
  expect(people.getByLabelText('Where Carla Reyes goes')).toHaveValue('account');
  await userEvent.click(within(dialog).getByRole('button', { name: 'Back' }));
  expect(within(dialog).getByLabelText('Team')).toHaveValue('acme');
  await userEvent.click(within(dialog).getByRole('button', { name: 'Next: people' }));
  expect(await within(dialog).findByLabelText('Where Newbie goes')).toHaveValue('skip');
}

test('the import keeps where the admin sent each person', async () => {
  await importPeople(await openImport([mockReadImport()]));
  const mapped = Object.fromEntries(mockImportPeople().map((p) => [p.username, p]));
  expect(mapped.ghopper).toMatchObject({
    action: 'account',
    accountId: '0193a5d0-0000-7000-8000-000000000002',
    suggested: false,
  });
  expect(mapped.newbie).toMatchObject({ action: 'skip', suggested: false });
  expect(mapped.ghost).toMatchObject({ action: 'skip', suggested: true });
  expect(mapped.former).toMatchObject({ action: 'new', deactivated: true });
  expect(mapped.creyes).toMatchObject({
    action: 'account',
    accountId: '0193a5d0-0000-7000-8000-000000000003',
  });
});
