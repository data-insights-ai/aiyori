// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { chatPages, renderChat } from '../../chat/testing';
import { mockConnectGoogle } from '../../connectors/mocks/connectors';
import { mockGoogleClient } from '../../connectors/mocks/installationApps';
import { meetings } from '../../meetings/mocks/meetings';
import { GoogleWorkspace } from '.';

// Administration → Google Workspace on the mocks, signed in as Ada, an
// admin: Google's OAuth client is set up (the connectors mock), no
// Pub/Sub topic is named (the meetings mock).

function renderPage() {
  renderChat('/admin/google-workspace', [
    ...chatPages,
    { path: '/admin/google-workspace', component: GoogleWorkspace },
  ]);
}

/** A value CopyValue shows: split where it may wrap, so found whole by
 * the innermost element holding all of it. */
const copyValue = (value: string) =>
  screen.findByText(
    (_, el) => el?.textContent === value && [...el.children].every((c) => c.textContent !== value),
  );

test('the Pub/Sub topic brings the calls’ transcripts', async () => {
  renderPage();
  expect(
    await copyValue(`${window.location.origin}/api/v1/meeting-events/google`),
  ).toBeInTheDocument();
  expect(await screen.findByText('Off: add a Pub/Sub topic above')).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Set up transcripts' }));
  await userEvent.type(screen.getByLabelText('Pub/Sub topic'), 'projects/aiyori-test/topics/meet');
  await userEvent.type(
    screen.getByLabelText('Push service account'),
    'push@aiyori-test.iam.gserviceaccount.com',
  );
  await userEvent.click(screen.getByRole('button', { name: 'Save' }));
  expect(await screen.findByText('On: they arrive through the Pub/Sub topic')).toBeInTheDocument();
  expect(meetings.google?.pushServiceAccount).toBe('push@aiyori-test.iam.gserviceaccount.com');
});

test('the OAuth client is set up with its redirect URI, and its secret is never shown', async () => {
  mockGoogleClient(undefined);
  renderPage();
  expect(await copyValue(`${window.location.origin}/connectors/callback`)).toBeInTheDocument();
  expect(await screen.findByText('Not set up')).toBeInTheDocument();
  expect(screen.queryByRole('heading', { name: 'Transcripts of calls' })).not.toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Set up the OAuth client' }));
  await userEvent.type(screen.getByLabelText('Client ID'), 'org-1.apps.googleusercontent.com');
  await userEvent.type(screen.getByLabelText('Client secret'), 'GOCSPX-secret');
  await userEvent.click(screen.getByRole('button', { name: 'Save' }));
  expect(await screen.findByText('org-1.apps.googleusercontent.com')).toBeInTheDocument();
  expect(screen.queryByText('GOCSPX-secret')).not.toBeInTheDocument();
  expect(await screen.findByRole('heading', { name: 'Transcripts of calls' })).toBeInTheDocument();
});

test('removing the OAuth client disconnects the accounts connected with it', async () => {
  mockConnectGoogle(['calendar']);
  renderPage();
  await userEvent.click(await screen.findByRole('button', { name: 'Remove the OAuth client' }));
  await userEvent.click(await screen.findByRole('button', { name: 'Remove' }));
  expect(await screen.findByText('Not set up')).toBeInTheDocument();
  expect(screen.queryByRole('heading', { name: 'Transcripts of calls' })).not.toBeInTheDocument();
});
