// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { channelDetailsPage, chatPages, engineering, renderChat } from '../../testing';

// Each tab of #engineering's details as Ada, an admin, sees them: the tab
// is the current place and shows its own content. The features' tests
// cover what each does.
const tabs: [string, { role: 'button' | 'heading' | 'list' | 'region'; name: string }][] = [
  ['About', { role: 'heading', name: 'Name, topic and description' }],
  ['Members', { role: 'list', name: 'Members' }],
  ['Files', { role: 'list', name: 'Files' }],
  ['Record', { role: 'heading', name: 'Decisions' }],
  ['Documents', { role: 'button', name: 'New document' }],
  ['Data sets', { role: 'button', name: 'New data set' }],
  ['Agents', { role: 'heading', name: 'Rules of #engineering' }],
  ['Meetings', { role: 'heading', name: 'Meeting transcripts' }],
  ['Retention', { role: 'heading', name: 'Message retention' }],
  ['Workflows', { role: 'heading', name: 'Workflow limits' }],
];

test('the details have these tabs, in order', async () => {
  renderChat(`/channels/${engineering}/details`, [...chatPages, channelDetailsPage]);
  const nav = await screen.findByRole('navigation', { name: 'Channel details' });
  expect(
    within(nav)
      .getAllByRole('link')
      .map((l) => l.textContent),
  ).toEqual(tabs.map(([name]) => name));
});

test.each(tabs)('the %s tab shows its content', async (tab, content) => {
  renderChat(`/channels/${engineering}/details`, [...chatPages, channelDetailsPage]);
  await userEvent.click(await screen.findByRole('link', { name: tab }));
  expect(await screen.findByRole('link', { name: tab, current: 'page' })).toBeInTheDocument();
  const section = screen.getByRole('region', { name: tab });
  expect(
    await within(section).findByRole(content.role, { name: content.name }),
  ).toBeInTheDocument();
});
