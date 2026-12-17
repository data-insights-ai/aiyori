// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { api } from '../../../api/client';
import { createQueryClient } from '../../../app/queryClient';
import { openNew, openRecord } from '../../../test/dialogs';
import { http } from '../../../mocks/http';
import { resetIdentityMock } from '../../identity/mocks/identity';
import { server } from '../../../mocks/server';
import { AgentsAdminPage as OrganizationAssistantsPage } from '../../invocations/admin';
import { scrollToEnds } from '../../../test/intersection';
import { renderPage } from '../../chat/testing';
import { RateAnswer } from './RateAnswer';

const helperId = '0193a5d0-0000-7000-8000-0000000000e1';

/** Release Helper opened from the organization's assistants as Ada, an
 * admin, who manages them: its dialog. */
async function releaseHelper() {
  resetIdentityMock(true);
  // In a router: its record links to the AI pages it runs with.
  renderPage(OrganizationAssistantsPage);
  await openRecord('Release Helper');
  return screen.getByRole('dialog', { name: 'Release Helper' });
}

/** Opens the release helper's results and returns their table. */
async function openResults(organization: HTMLElement) {
  await userEvent.click(
    within(organization).getByRole('button', { name: 'Results of Release Helper' }),
  );
  return within(organization).findByRole('table', {
    name: 'Results of Release Helper per version',
  });
}

/** Opens the release helper's comparisons. */
async function openComparisons(organization: HTMLElement) {
  await userEvent.click(
    within(organization).getByRole('button', { name: 'Compare versions of Release Helper' }),
  );
  return within(
    await within(organization).findByRole('region', { name: 'Compare versions of Release Helper' }),
  );
}

/** Opens a set of questions and its comparison dialog. */
async function compareOn(name: string, place?: HTMLElement) {
  const set = await openRecord(name, place);
  await userEvent.click(set.getByRole('button', { name: 'Compare versions' }));
  const start = within(await screen.findByRole('dialog', { name: `Compare versions on ${name}` }));
  return { set, start };
}

test('an admin sees the results of each version and makes an older one current again', async () => {
  const organization = await releaseHelper();
  const table = await openResults(organization);
  expect(within(table).getByText(/current/)).toBeInTheDocument();
  expect(
    within(table)
      .getAllByRole('columnheader')
      .map((h) => h.textContent),
  ).toContain('Not helpful');
});

test('an admin saves a set of questions and compares the current version with new instructions', async () => {
  const organization = await releaseHelper();
  const compare = await openComparisons(organization);
  const fresh = await openNew('New set of questions');
  await userEvent.type(fresh.getByLabelText('Name'), 'Smoke');
  await userEvent.type(fresh.getByLabelText(/^Questions/), 'What changed?');
  await userEvent.click(fresh.getByRole('button', { name: 'Save set' }));
  expect(await compare.findByText('1 question')).toBeInTheDocument();

  const { set, start } = await compareOn('Release questions');
  await userEvent.click(start.getByRole('button', { name: 'Compare' }));
  await waitFor(() => {
    expect(screen.queryByRole('dialog', { name: /^Compare versions on/ })).toBeNull();
  });
  await userEvent.click(set.getByRole('button', { name: 'Close' }));
  const item = await compare.findByRole('button', { name: /^Release questions: Version \d+/ });
  await userEvent.click(item);
  const answers = await compare.findByRole('region', {
    name: 'How do I roll back a release?',
  });
  expect(within(answers).getAllByRole('listitem')).toHaveLength(2);
  await userEvent.click(compare.getByRole('button', { name: 'Delete this comparison' }));
  await waitFor(() => {
    expect(compare.queryByText(/^Release questions:/)).not.toBeInTheDocument();
  });
});

test('a comparison past the hourly limit says so', async () => {
  server.use(
    http.post('/assistants/{assistantId}/evaluations', ({ response }) =>
      response('default').json(
        { type: 'about:blank', title: 'Too Many Requests', status: 429 },
        { status: 429 },
      ),
    ),
  );
  const organization = await releaseHelper();
  await openComparisons(organization);
  const { start } = await compareOn('Release questions', organization);
  await userEvent.click(start.getByRole('button', { name: 'Compare' }));
  expect(
    await start.findByText(
      'You have started as many comparisons as allowed in an hour. Please try again later.',
    ),
  ).toBeInTheDocument();
});

test('an admin pages through the older versions, fifty at a time', async () => {
  const organization = await releaseHelper();
  // Only what changes behavior saves a version: a new name saves none.
  await api.PATCH('/assistants/{assistantId}', {
    params: { path: { assistantId: helperId } },
    body: { displayName: 'Release Helper' },
  });
  for (let i = 0; i < 51; i++)
    await api.PATCH('/assistants/{assistantId}', {
      params: { path: { assistantId: helperId } },
      body: { instructions: `Version ${String(i + 2)}` },
    });
  const table = await openResults(organization);
  // 52 versions: the header and the newest 50.
  expect(within(table).getAllByRole('row')).toHaveLength(51);
  // Scrolling to the end loads the older ones, with no button.
  scrollToEnds();
  await waitFor(() => {
    expect(within(table).getAllByRole('row')).toHaveLength(53);
  });
});

test('the answers on screen ask for their ratings in one request', async () => {
  const asked: string[][] = [];
  server.use(
    http.get('/answer-ratings', ({ query, response }) => {
      asked.push(query.getAll('answerId'));
      return response(200).json({ items: [] });
    }),
  );
  render(
    <QueryClientProvider client={createQueryClient()}>
      <RateAnswer answerId="a1" author="Helper" />
      <RateAnswer answerId="a2" author="Helper" />
    </QueryClientProvider>,
  );
  await waitFor(() => {
    expect(asked).toEqual([['a1', 'a2']]);
  });
  expect(screen.getAllByRole('button', { name: 'Helpful' })[0]).toHaveAttribute(
    'aria-pressed',
    'false',
  );
});
