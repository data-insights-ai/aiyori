// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Outlet } from '@tanstack/react-router';
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { chooseFilter } from '../../test/filters';

import { chatPages, engineering, renderChat } from '../chat/testing';
import { SearchBox } from './SearchBox';
import { SearchRoute } from './SearchPage';
import { searchParams } from './searchParams';

// The search on the chat mock's demo (src/features/chat/mocks/chatSeed.ts), signed in as
// Ada: the search field above every page, the results page, the chat.
function renderAt(path: string) {
  return renderChat(
    path,
    [
      ...chatPages,
      { path: '/', component: () => null },
      { path: '/search', component: SearchRoute, validateSearch: searchParams },
    ],
    () => (
      <>
        <SearchBox />
        <Outlet />
      </>
    ),
  );
}

test('the search of the app bar shows the results by channel', async () => {
  const router = renderAt('/');
  const field = await screen.findByRole('searchbox', { name: 'Search messages' });
  await userEvent.type(field, 'migration{Enter}');

  const group = await screen.findByRole('region', { name: '#engineering' });
  expect(router.state.location.search).toEqual({ q: 'migration' });
  // The field shows the query; nothing repeats it. Each channel is an h2.
  expect(screen.queryByText(/migration”/)).not.toBeInTheDocument();
  expect(
    within(group).getByRole('heading', { level: 2, name: '#engineering' }),
  ).toBeInTheDocument();
  expect(screen.getAllByRole('status').some((s) => s.textContent.includes('2 results'))).toBe(true);
  await waitFor(() => {
    const marks = group.querySelectorAll('mark');
    expect([...marks].map((m) => m.textContent)).toEqual(['Migration', 'migration']);
  });
});

// "/" starts a command in the composer, so outside a field it is no key
// of the search: the design system's SearchField would take it.
test('"/" does not jump to the search', async () => {
  renderAt('/');
  const field = await screen.findByRole('searchbox', { name: 'Search messages' });
  expect(field).not.toHaveAttribute('aria-keyshortcuts');
  await userEvent.keyboard('/');
  expect(field).not.toHaveFocus();
});

test('a reply opens its thread at the reply', async () => {
  const router = renderAt('/search?q=Migration%20ran');
  const group = await screen.findByRole('region', { name: '#engineering' });
  await userEvent.click(
    await within(group).findByRole('link', { name: /Migration ran on the copy/ }),
  );

  const thread = await screen.findByRole('region', { name: 'Thread' });
  expect(await within(thread).findByText(/Migration ran on the copy/)).toBeInTheDocument();
  const search = router.state.location.search as { thread?: string; message?: string };
  expect(search.thread).toBeDefined();
  expect(search.message).toBeDefined();
  expect(search.message).not.toBe(search.thread);
  await waitFor(() => {
    expect(thread.querySelector('.msg-article.is-target')).toHaveTextContent(
      /Migration ran on the copy/,
    );
  });
});

test('filters narrow, and nothing found is said', async () => {
  renderAt('/search?q=from%3A%40carla%20is%3Athread');
  const group = await screen.findByRole('region', { name: '#engineering' });
  expect(within(group).getAllByRole('listitem')).toHaveLength(1);
  expect(await within(group).findByText('Integration tests pass on main.')).toBeInTheDocument();
});

test('a search without matches says so', async () => {
  renderAt('/search?q=nonexistentword');
  expect(await screen.findByText('No messages found')).toBeInTheDocument();
  expect(screen.getByRole('searchbox', { name: 'Search messages' })).toHaveValue('nonexistentword');
});

test('a link to a message that is gone says so and focuses the channel', async () => {
  renderAt(`/channels/${engineering}?message=0193a5d0-0000-7000-9000-999999999999`);
  expect(await screen.findByText(/This message is no longer here/)).toBeInTheDocument();
  await waitFor(() => {
    expect(screen.getByRole('heading', { level: 1 })).toHaveFocus();
  });
});

test('the results are newest first, and the best match first when chosen', async () => {
  // "re" matches twice in the deploy bot's release notes, once in Carla's newer request for a review.
  const router = renderAt('/search?q=re');
  const first = async () => {
    const group = await screen.findByRole('region', { name: '#engineering' });
    return within(group).getAllByRole('link')[0]?.textContent ?? '';
  };
  await waitFor(async () => {
    expect(await first()).toMatch(/review it/);
  });
  expect(screen.getByRole('button', { name: /^Sort results/ })).toHaveTextContent('Newest');

  await chooseFilter('Sort results', 'Most relevant');
  expect(router.state.location.search).toEqual({ q: 're', sort: 'relevance' });
  await waitFor(async () => {
    expect(await first()).toMatch(/Release notes/);
  });

  // A new search keeps the order.
  await userEvent.type(screen.getByRole('searchbox', { name: 'Search messages' }), 'l{Enter}');
  await waitFor(() => {
    expect(router.state.location.search).toEqual({ q: 'rel', sort: 'relevance' });
  });
});

test('a hit reads as plain text, without the marks of emphasis', async () => {
  renderAt('/search?q=deployed');
  const group = await screen.findByRole('region', { name: '#engineering' });
  await waitFor(() => {
    expect(group).toHaveTextContent('Deployed v0.4 to staging');
  });
  expect(group).not.toHaveTextContent('_staging_');
});
