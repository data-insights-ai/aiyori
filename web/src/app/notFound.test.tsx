// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { problem } from '../mocks/problem';
import { http } from '../mocks/http';
import { server } from '../mocks/server';
import { renderApp } from './testing';

const nowhere = '0193a5d0-0000-7000-9000-0000000000ff';

test.each(['/nope', '/admin/nope', '/settings/nope/further'])(
  '%s says there is no such page, in the frame, with a way on',
  async (path) => {
    const router = renderApp(path);
    expect(
      await screen.findByRole('heading', { name: 'Page not found', level: 1 }),
    ).toBeInTheDocument();
    expect(screen.getByRole('navigation', { name: 'Workspace' })).toBeInTheDocument();
    await userEvent.click(screen.getByRole('link', { name: 'Go to Activity' }));
    expect(router.state.location.pathname).toBe('/');
  },
);

test.each([
  [`/channels/${nowhere}`, 'This conversation is not available'],
  [`/channels/${nowhere}/details`, 'This conversation is not available'],
  [`/people/${nowhere}`, 'This person is not available'],
  [`/workflows/${nowhere}`, 'This workflow is not available'],
  [`/messages/${nowhere}`, 'This message is not available'],
])('%s, where nothing is, says so without asking to try again', async (path, title) => {
  renderApp(path);
  expect(await screen.findByText(title)).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Try again' })).toBeNull();
  expect(screen.queryByText('No messages yet')).toBeNull();
});

test('a message that could not be read is no missing one', async () => {
  server.use(
    http.get('/messages/{messageId}', ({ response }) =>
      response('default').json(problem(500), { status: 500 }),
    ),
  );
  renderApp(`/messages/${nowhere}`);
  expect(await screen.findByRole('button', { name: 'Try again' })).toBeInTheDocument();
  expect(screen.queryByText('This message is not available')).toBeNull();
});
