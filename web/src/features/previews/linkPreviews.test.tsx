// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor } from '@testing-library/react';

import { general, renderChat } from '../chat/testing';
import { resetPreferencesMock } from '../people/mocks/preferences';

// Carla's "Team calendar" preview in #general on the mocks: hidden for a
// reader who turned link previews off, shown to one who only turned off
// previews of their own new links.

afterEach(() => {
  resetPreferencesMock();
});

test('a reader who turned off previews of their own new links still sees the previews of others', async () => {
  resetPreferencesMock({ previewMyLinks: false });
  renderChat(`/channels/${general}`);
  expect(await screen.findByRole('link', { name: 'Team calendar' })).toHaveAttribute(
    'href',
    'https://example.org/calendar',
  );
});

test('a reader who turned link previews off sees none', async () => {
  resetPreferencesMock({ linkPreviews: false });
  renderChat(`/channels/${general}`);
  await screen.findByText(/The office is closed/);
  await waitFor(() => {
    expect(screen.queryByRole('link', { name: 'Team calendar' })).not.toBeInTheDocument();
  });
});
