// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, within } from '@testing-library/react';

import { renderApp } from '../testing';

// Administration → Limits holds every limit on what agents use, each with
// what the busiest used of it, from every feature that adds one.

test('the Limits page shows each limit beside what the busiest used of it', async () => {
  renderApp('/admin/limits');

  const invocations = await screen.findByRole('region', { name: 'Agent invocations' });
  expect(await within(invocations).findByText('30 an hour')).toBeInTheDocument();
  // The mock's invocations are older than an hour.
  expect(
    within(invocations).getByText('Nobody asked agents in the last hour.'),
  ).toBeInTheDocument();
  expect(
    within(invocations).getByText('No conversation asked agents in the last hour.'),
  ).toBeInTheDocument();

  const runs = await screen.findByRole('region', { name: 'Runs per person' });
  const people = await within(runs).findByRole('table', {
    name: 'People with the most runs in the last hour',
  });
  expect(within(people).getByText('4 of 30')).toBeInTheDocument();

  expect(await screen.findByRole('region', { name: 'Money per person' })).toBeInTheDocument();
  const workflows = await screen.findByRole('region', { name: 'Workflow runs' });
  expect(
    await within(workflows).findByRole('link', { name: "Change them in the workflows' policy" }),
  ).toBeInTheDocument();
});
