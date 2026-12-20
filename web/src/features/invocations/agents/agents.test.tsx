// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { http } from '../../../mocks/http';
import { server } from '../../../mocks/server';
import { scrollToEnds } from '../../../test/intersection';
import { renderPage } from '../../chat/testing';
import { mockAgentPageSize } from '../mocks/agentRecords';
import { mockAgentHost } from '../mocks/agents';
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
    'In Aiyori · Reads where it is no member: The thread',
  );
  await userEvent.click(screen.getByRole('tab', { name: 'Organization' }));
  const organization = screen.getByRole('tabpanel', { name: 'Organization' });
  expect(
    await within(organization).findByRole('button', { name: /^Release Helper/ }),
  ).toBeVisible();
  expect(await row('Research agent')).toHaveTextContent(
    `Outside · ${mockAgentHost} · Reads where it is no member: The message that asks it`,
  );
});

test('the administration lists the people’s agents with their owners, and no workflow’s account', async () => {
  renderPage(AgentsAdminPage);
  const outside = await row('Research agent');
  // Every row has its mark, so the names line up: an outside agent's
  // from its name, a hosted one's own initials.
  expect(outside.querySelector('.avatar')).toHaveTextContent('RA');
  expect((await row('Release Helper')).querySelector('.avatar')).toHaveTextContent('RH');
  // A workflow's or an integration's account is no agent (ADR 0040).
  expect(screen.queryByRole('button', { name: /^Deploy bot/ })).not.toBeInTheDocument();
  await userEvent.click(screen.getByRole('tab', { name: "People's" }));
  expect(await row('Research Aid')).toHaveTextContent('Ada Admin');
});

test('the list goes on page by page, from the hosted agents into the outside ones', async () => {
  const pages: (string | null)[] = [];
  server.use(
    http.get('/agents', ({ query }) => {
      // The list's own pages, not the hosted agents' settings, which
      // read every page at once.
      if (query.get('limit') !== '200') pages.push(query.get('cursor'));
      return undefined; // the mock's own page
    }),
  );
  // A page of one: the organization's hosted agent, then the people's,
  // then the outside ones, each as the end comes into view.
  mockAgentPageSize(1);
  renderPage(AgentsAdminPage);
  await waitFor(() => {
    expect(pages).toHaveLength(1);
  });
  for (let i = 1; i < 20 && !screen.queryByRole('button', { name: /^Research agent/ }); i++) {
    scrollToEnds();
    await waitFor(() => {
      expect(pages.length).toBeGreaterThan(i);
    });
  }
  expect(await row('Release Helper')).toBeInTheDocument();
  expect(await row('Research agent')).toHaveTextContent('Outside');
  expect(pages[0]).toBeNull();
  expect(pages.length).toBeGreaterThan(2);
  expect(pages.slice(1).every((c) => c !== null)).toBe(true);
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
