// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Outlet } from '@tanstack/react-router';
import { act, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { mockRealtime } from '../../mocks/realtime';
import { chooseFilter } from '../../test/filters';
import { matchOnly } from '../../test/media';

import { channelDetailsPage, chatPages, engineering, renderChat } from '../chat/testing';
import { state } from '../chat/mocks/chatState';
import { mockDocument } from '../documents/mocks/documents';
import { documentPage } from '../documents/testing';
import { mockAccounts, mockMeAs } from '../identity/mocks/identity';
import { mockAutomationEntries } from '../memory/mocks/memory';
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
      channelDetailsPage,
      documentPage,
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
  const field = await screen.findByRole('searchbox', { name: 'Search messages and documents' });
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

const migration = () => state.messages.find((m) => m.markdown.includes('Migration ran'));
const deleted = () => {
  const m = migration();
  state.messages = state.messages.filter((x) => x !== m);
  return m;
};

test('a message deleted meanwhile leaves the results on screen', async () => {
  renderAt('/search?q=Migration%20ran');
  await screen.findByRole('region', { name: '#engineering' });
  act(() => {
    const m = deleted();
    mockRealtime.emit(`channel:${engineering}`, {
      type: 'message.deleted',
      channelId: engineering,
      ...(m && { messageId: m.id }),
      ...(m?.threadRootId && { threadRootId: m.threadRootId }),
    });
  });
  expect(await screen.findByText('Nothing found')).toBeInTheDocument();
});

test('a search opened again finds what is there now', async () => {
  const router = renderAt('/search?q=Migration%20ran');
  await screen.findByRole('region', { name: '#engineering' });
  await act(() => router.navigate({ to: '/' }));
  deleted();
  await act(() => router.navigate({ to: '/search', search: { q: 'Migration ran' } }));
  expect(await screen.findByText('Nothing found')).toBeInTheDocument();
});

// "/" starts a command in the composer, so outside a field it is no key
// of the search: the design system's SearchField would take it.
test('"/" does not jump to the search', async () => {
  renderAt('/');
  const field = await screen.findByRole('searchbox', { name: 'Search messages and documents' });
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
  expect(await screen.findByText('Nothing found')).toBeInTheDocument();
  expect(screen.getByRole('searchbox', { name: 'Search messages and documents' })).toHaveValue(
    'nonexistentword',
  );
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
  await userEvent.type(
    screen.getByRole('searchbox', { name: 'Search messages and documents' }),
    'l{Enter}',
  );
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

const paragraph = (text: string) => ({ type: 'paragraph', content: [{ type: 'text', text }] });

test('a document that matches opens at the block with the words', async () => {
  const scrolled = vi.spyOn(Element.prototype, 'scrollIntoView');
  const d = mockDocument(engineering, 'Offsite', mockAccounts()[1]?.id, {
    type: 'doc',
    content: [paragraph('Where we go'), paragraph('The zeppelin leaves at nine')],
  });
  const router = renderAt('/search?q=zeppelin');
  const group = await screen.findByRole('region', { name: 'Documents and record' });
  expect(screen.getAllByRole('status').some((s) => s.textContent.includes('1 result'))).toBe(true);
  const link = await within(group).findByRole('link', {
    name: /Offsite.*Document · #engineering.*zeppelin/,
  });
  expect(link.querySelector('mark')).toHaveTextContent('zeppelin');
  await userEvent.click(link);

  const text = await screen.findByRole('textbox', { name: 'Text of Offsite' });
  expect(router.state.location.pathname).toBe(`/channels/${engineering}/documents/${d.id}`);
  await waitFor(() => {
    expect(text.querySelector('.is-found')).toHaveTextContent('The zeppelin leaves at nine');
  });
  expect(scrolled.mock.contexts).toContain(text.querySelector('.is-found'));
  expect(text).toHaveFocus();
  expect(screen.getByText('The search result is marked in the text.')).toHaveRole('status');
});

test('on a touch screen the block is shown without opening the keyboard', async () => {
  matchOnly('(pointer: coarse), (max-width: 720px)');
  const scrolled = vi.spyOn(Element.prototype, 'scrollIntoView');
  mockDocument(engineering, 'Offsite', mockAccounts()[1]?.id, {
    type: 'doc',
    content: [paragraph('Where we go'), paragraph('The zeppelin leaves at nine')],
  });
  renderAt('/search?q=zeppelin');
  const group = await screen.findByRole('region', { name: 'Documents and record' });
  await userEvent.click(await within(group).findByRole('link', { name: /Offsite/ }));
  const text = await screen.findByRole('textbox', { name: 'Text of Offsite' });
  expect(await screen.findByText('The search result is marked in the text.')).toHaveRole('status');
  expect(scrolled.mock.contexts).toContain(text.querySelector('.is-found'));
  expect(text).not.toHaveFocus();
});

test('an entry of the record that matches opens in it', async () => {
  mockAutomationEntries(engineering, crypto.randomUUID(), 1);
  renderAt('/search?q=standup%20note');
  const group = await screen.findByRole('region', { name: 'Documents and record' });
  await userEvent.click(
    await within(group).findByRole('link', { name: /Decision.*Standup note 1/ }),
  );
  expect(await screen.findByRole('dialog', { name: 'Standup note 1' })).toBeInTheDocument();
});

test('a guest opens an entry of the record too, and only reads it', async () => {
  mockAutomationEntries(engineering, crypto.randomUUID(), 1);
  renderAt('/search?q=standup%20note');
  mockMeAs('guest');
  const group = await screen.findByRole('region', { name: 'Documents and record' });
  await userEvent.click(await within(group).findByRole('link', { name: /Standup note 1/ }));
  const entry = await screen.findByRole('dialog', { name: 'Standup note 1' });
  expect(within(entry).queryByRole('button', { name: /Undo|Confirm/ })).not.toBeInTheDocument();
});

test('a title and a block that match alike open the block', async () => {
  mockDocument(engineering, 'Zeppelin', mockAccounts()[1]?.id, {
    type: 'doc',
    content: [paragraph('Intro'), paragraph('The zeppelin leaves at nine')],
  });
  renderAt('/search?q=zeppelin');
  const group = await screen.findByRole('region', { name: 'Documents and record' });
  expect(await within(group).findByRole('link')).toHaveAttribute(
    'href',
    expect.stringMatching(/block=1$/),
  );
});
