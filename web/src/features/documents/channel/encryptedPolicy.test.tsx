// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Who creates documents in an encrypted conversation: whom the workspace's
// policy lets, as in any other.
import { act, screen } from '@testing-library/react';

import { channelDetailsPage, chatPages, general, openAdd, renderChat } from '../../chat/testing';
import { ada, bob, bothIn, encrypts } from '../../encryption/testing';
import { mockMeAs, mockSignInAs } from '../../identity/mocks/identity';
import { preloadSlots } from '../../slots';
import { mockPolicy } from '../mocks/documents';

beforeAll(preloadSlots);
encrypts(general);
beforeEach(() => bothIn(general));

test.each([
  ['a member', bob, false],
  ['an owner', ada, true],
])('where only channel owners create documents, %s is offered it or not', async (_, who, may) => {
  mockPolicy().creators = 'managers';
  const router = renderChat(`/channels/${general}`, [...chatPages, channelDetailsPage]);
  mockSignInAs(who);
  mockMeAs('member');
  const add = await openAdd();
  expect(add.getByRole('button', { name: /Attach/ })).toBeInTheDocument();
  expect(add.queryAllByRole('button', { name: 'Document…' })).toHaveLength(may ? 1 : 0);
  await act(() =>
    router.navigate({
      to: '/channels/$channelId/details/$tab',
      params: { channelId: general, tab: 'documents' },
    }),
  );
  expect(await screen.findByText(/^No documents/)).toBeInTheDocument();
  expect(screen.queryAllByText(/^Create one here/)).toHaveLength(may ? 1 : 0);
  expect(screen.queryAllByRole('button', { name: 'New document' })).toHaveLength(may ? 1 : 0);
  expect(screen.queryByRole('button', { name: 'Channel document' })).not.toBeInTheDocument();
});
