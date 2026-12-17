// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { http } from '../../../mocks/http';
import { server } from '../../../mocks/server';
import { renderPage } from '../../chat/testing';
import { AgentsAdminPage } from '../admin';
import { AgentsSettingsPage } from '../settings';

/** The row of an agent by its name, and what it says. */
async function row(name: string) {
  const button = await screen.findByRole('button', { name: new RegExp(`^${name}`) });
  // The design system's record card around the row's heading.
  const record = button.closest('.di-record');
  if (!record) throw new Error(`no row ${name}`);
  return record;
}

test('the settings list one’s own agents and the organization’s, each by how it runs and what it reads', async () => {
  renderPage(AgentsSettingsPage);
  expect(await screen.findByRole('tab', { name: 'Yours', selected: true })).toBeInTheDocument();
  expect(await row('Research Aid')).toHaveTextContent(
    'Assistant · Reads where it is no member: The thread',
  );
  await userEvent.click(screen.getByRole('tab', { name: 'Organization' }));
  const organization = screen.getByRole('tabpanel', { name: 'Organization' });
  expect(
    await within(organization).findByRole('button', { name: /^Release Helper/ }),
  ).toBeVisible();
  expect(await row('Research agent')).toHaveTextContent(
    'Outside agent · Reads where it is no member: The message that asks it',
  );
});

test('the administration lists the people’s agents with their owners, and an app only as a member', async () => {
  renderPage(AgentsAdminPage);
  expect(await row('Deploy bot')).toHaveTextContent('App · Only where it is a member');
  await userEvent.click(screen.getByRole('tab', { name: "People's" }));
  expect(await row('Research Aid')).toHaveTextContent('Ada Admin');
});

test('a list that did not load says so and is not shown as empty', async () => {
  server.use(
    http.get('/agents', ({ response }) =>
      response('default').json(
        { type: 'about:blank', title: 'Internal Server Error', status: 500 },
        { status: 500 },
      ),
    ),
  );
  renderPage(AgentsSettingsPage);
  expect(await screen.findByText('Something went wrong. Please try again.')).toBeInTheDocument();
  expect(screen.queryByText('No agents of your own yet')).not.toBeInTheDocument();
});
