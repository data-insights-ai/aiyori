// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import { server } from '../../../mocks/server';
import { recordGets } from '../../../test/requests';
import { state } from '../../chat/mocks/chatState';
import {
  channelDetailsPage,
  chatPages,
  engineering,
  general,
  renderChat,
} from '../../chat/testing';
import { mockAccounts } from '../../identity/mocks/identity';
import { mockChannelDocument } from '../mocks/channelDocument';
import { mockContentOf, mockDocument } from '../mocks/documents';
import { documentPage } from '../testing';

// Signed in as Ada, who owns #general; Bob owns #engineering.

const bob = () => mockAccounts()[1]?.id ?? '';
const pages = [...chatPages, documentPage, channelDetailsPage];

/** Makes the channel one Ada was just added to. */
function justAdded(channelId: string) {
  state.reads.delete(channelId);
  state.readAt.delete(channelId);
}

test('the channel menu opens the channel’s document, created with its sections on first use', async () => {
  const router = renderChat(`/channels/${general}`, pages);
  await userEvent.click(await screen.findByRole('button', { name: /general/ }));
  await userEvent.click(await screen.findByRole('menuitem', { name: 'Channel document' }));
  const field = await screen.findByRole('textbox', { name: 'Text of general' });
  const headings = within(field)
    .getAllByRole('heading', { level: 2 })
    .map((h) => h.textContent);
  expect(headings).toEqual([
    'Purpose',
    'Decisions',
    'Open questions',
    'Action items',
    'Links and files',
  ]);
  const id = router.state.location.pathname.split('/').at(-1) ?? '';
  expect(JSON.stringify(mockContentOf(id))).toContain('"kind":"entries"');
});

test('the menu of whoever may write shows the document without asking for one that is not there', async () => {
  const { asked, stop } = recordGets();
  renderChat(`/channels/${general}`, pages);
  await userEvent.click(await screen.findByRole('button', { name: /general/ }));
  expect(await screen.findByRole('menuitem', { name: 'Channel document' })).toBeVisible();
  stop();
  expect(asked).not.toContain(`/channels/${general}/document`);
});

test('a new member’s first look at a channel is its document, the next one its messages', async () => {
  justAdded(engineering);
  const document = mockChannelDocument(engineering, bob());
  const router = renderChat(`/channels/${engineering}`, pages);
  expect(await screen.findByRole('textbox', { name: `Text of ${document.title}` })).toBeVisible();
  await router.navigate({ to: '/channels/$channelId', params: { channelId: engineering } });
  expect(await screen.findByRole('feed')).toBeInTheDocument();
  await waitFor(() => {
    expect(state.readAt.get(engineering)).toBeDefined();
  });
  expect(router.state.location.pathname).toBe(`/channels/${engineering}`);
});

test('someone in the channel stays there when its document is made later', async () => {
  justAdded(engineering);
  const asked: number[] = [];
  server.use(
    http.get(
      '/channels/{channelId}/document',
      ({ response }) => {
        asked.push(404);
        return response('default').json(problem(404), { status: 404 });
      },
      { once: true },
    ),
  );
  const router = renderChat(`/channels/${engineering}`, pages);
  await waitFor(() => {
    expect(asked).toEqual([404]);
  });
  await waitFor(() => {
    expect(state.readAt.get(engineering)).toBeDefined();
  });
  mockChannelDocument(engineering, bob());
  // Its card is there, so the news has arrived.
  await screen.findByRole('link', { name: /engineering/ });
  expect(router.state.location.pathname).toBe(`/channels/${engineering}`);
});

test('who joins a channel from its page sees its document first', async () => {
  justAdded(engineering);
  state.members.get(engineering)?.delete(mockAccounts()[0]?.id ?? '');
  const document = mockChannelDocument(engineering, bob());
  renderChat(`/channels/${engineering}`, pages);
  await userEvent.click(await screen.findByRole('button', { name: /^Join/ }));
  expect(
    await screen.findByRole('textbox', { name: `Text of ${document.title}` }),
  ).toBeInTheDocument();
});

test('an owner makes another document the channel’s, which then cannot be deleted', async () => {
  const first = mockChannelDocument(general);
  const other = mockDocument(general, 'Handbook');
  renderChat(`/channels/${general}/documents/${other.id}`, pages);
  await userEvent.click(await screen.findByRole('button', { name: 'Document actions' }));
  await userEvent.click(
    await screen.findByRole('menuitem', { name: 'Make this the channel document' }),
  );
  await waitFor(async () => {
    const menu = screen.queryByRole('menuitem', { name: 'Rename' });
    if (!menu) await userEvent.click(screen.getByRole('button', { name: 'Document actions' }));
    expect(screen.queryByRole('menuitem', { name: 'Delete document' })).not.toBeInTheDocument();
  });
  expect(first.id).not.toBe(other.id);
});

test('the details list the channel’s document as such', async () => {
  mockChannelDocument(general);
  renderChat(`/channels/${general}/details/documents`, pages);
  await screen.findByText(/^Edited/);
  // The button that opens it, and the word in its row.
  expect(screen.getAllByText('Channel document')).toHaveLength(2);
});
