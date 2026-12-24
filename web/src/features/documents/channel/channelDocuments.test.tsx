// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { act, screen, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { state } from '../../chat/mocks/chatState';
import { mockAccounts, mockMeAs } from '../../identity/mocks/identity';
import {
  channelDetailsPage,
  chatPages,
  general,
  openAdd,
  renderChat,
  renderPage,
} from '../../chat/testing';
import { mockDocument, mockPolicy } from '../mocks/documents';
import { DocumentPolicy } from '../policy/DocumentPolicy';
import { preloadSlots } from '../../slots';
import { documentPage } from '../testing';

beforeAll(preloadSlots);

test('a document is created from the composer, opens, and its message shows its card', async () => {
  const router = renderChat(`/channels/${general}`, [...chatPages, documentPage]);
  await userEvent.click((await openAdd()).getByRole('button', { name: 'Document…' }));
  const dialog = within(await screen.findByRole('dialog', { name: 'New document' }));
  expect(dialog.getByRole('button', { name: 'Create' })).toBeDisabled();
  await userEvent.type(dialog.getByRole('textbox', { name: 'Title' }), 'Offsite');
  await userEvent.click(dialog.getByRole('button', { name: 'Create' }));
  await screen.findByRole('textbox', { name: 'Text of Offsite' });
  expect(router.state.location.pathname).toMatch(new RegExp(`^/channels/${general}/documents/`));

  await act(() => router.navigate({ to: '/channels/$channelId', params: { channelId: general } }));
  const open = await screen.findByRole('link', { name: 'Open Offsite' });
  expect(open).toHaveAttribute('href', expect.stringContaining('/documents/'));
});

test('the details list the conversation’s documents with who edited them, and add one', async () => {
  mockDocument(general, 'Older', mockAccounts()[1]?.id);
  mockDocument(general, 'Newer');
  renderChat(`/channels/${general}/details/documents`, [channelDetailsPage]);
  const rows = await screen.findAllByRole('heading', { name: /Older|Newer/ });
  expect(rows.map((r) => r.textContent)).toEqual(['Newer', 'Older']);
  expect(await screen.findByText(/^Edited .* by Bob$/)).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'New document' }));
  expect(await screen.findByRole('dialog', { name: 'New document' })).toBeInTheDocument();
});

test('where only channel owners create documents, a member is offered none', async () => {
  mockPolicy().creators = 'managers';
  const plain = state.channels.find((c) => c.name === 'design')?.id ?? '';
  const router = renderChat(`/channels/${plain}`, [...chatPages, channelDetailsPage]);
  mockMeAs('member');
  const add = await openAdd();
  expect(add.getByRole('button', { name: /Attach/ })).toBeInTheDocument();
  expect(add.queryByRole('button', { name: 'Document…' })).not.toBeInTheDocument();
  await act(() =>
    router.navigate({
      to: '/channels/$channelId/details/$tab',
      params: { channelId: plain, tab: 'documents' },
    }),
  );
  expect(await screen.findByText(/^No documents/)).toBeInTheDocument();
  expect(screen.queryByText(/^Create one here/)).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'New document' })).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Channel document' })).not.toBeInTheDocument();
});

test('the policy keeps to the operator’s ceilings and saves sizes in bytes', async () => {
  renderPage(DocumentPolicy);
  await userEvent.click(await screen.findByRole('button', { name: /^Edit/ }));
  await userEvent.click(screen.getByRole('radio', { name: /^Channel owners/ }));
  const size = screen.getByRole('spinbutton', { name: 'Size of a document (KiB)' });
  await userEvent.clear(size);
  await userEvent.type(size, '99999');
  await userEvent.click(screen.getByRole('button', { name: 'Save' }));
  expect(size).toBeInvalid();
  expect(mockPolicy().version).toBe(0);
  await userEvent.clear(size);
  await userEvent.type(size, '1024');
  await userEvent.click(screen.getByRole('button', { name: 'Save' }));
  expect(await screen.findByRole('button', { name: /^Edit/ })).toBeInTheDocument();
  expect(mockPolicy()).toMatchObject({
    creators: 'managers',
    limits: { stateBytes: 1_048_576, perConversation: 200 },
  });
});
