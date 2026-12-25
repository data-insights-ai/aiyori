// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// What a person is told before they let go of someone's changes.
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { recordGets } from '../../../test/requests';
import { state } from '../../chat/mocks/chatState';
import { general, renderPage } from '../../chat/testing';
import { engineOf } from '../../encryption/engineClient';
import { ada, bob } from '../../encryption/testing';
import { mockMeAs } from '../../identity/mocks/identity';
import { mockPolicy } from '../mocks/documents';
import { emptyText } from '../encrypted';
import { openDocumentOf } from '../encrypted/openDocument';
import { Settling } from './Settling';

test('who starts anew at an entry of someone not trusted reads whose changes go, and how to keep them', async () => {
  const open = openDocumentOf(engineOf(ada), { id: 'one', channelId: general, messageId: 'm' });
  const shown = {
    ...open.state().shown,
    phase: 'stopped' as const,
    stop: { why: 'sender' as const, version: 2, by: bob },
  };
  const onStartAnew = vi.fn(() => Promise.resolve());
  renderPage(() => <Settling open={open} shown={shown} writes onStartAnew={onStartAnew} />);
  expect(await screen.findByText(/accept Bob’s new key, their changes are kept/)).toBeVisible();
  await userEvent.click(screen.getByRole('button', { name: 'Start from the stored text' }));
  const asked = within(await screen.findByRole('dialog', { name: 'Go on without Bob’s changes?' }));
  expect(asked.getByText(/before Bob’s change is then taken for everyone/)).toBeVisible();
  await userEvent.click(asked.getByRole('button', { name: 'Start from the stored text' }));
  expect(onStartAnew).toHaveBeenCalledOnce();
});

test('who may not create documents is not offered to keep their text as a new one', async () => {
  mockPolicy().creators = 'managers';
  const { asked, stop } = recordGets();
  const channelId = state.channels.find((c) => c.name === 'design')?.id ?? '';
  const open = openDocumentOf(engineOf(bob), { id: 'two', channelId, messageId: 'm' });
  const text = emptyText('Offsite');
  const option = { hash: 'h', by: bob, at: new Date().toISOString(), text };
  const shown = {
    ...open.state().shown,
    contest: { options: [option] },
    stood: { held: { text } },
  } as unknown as Parameters<typeof Settling>[0]['shown'];
  const settling = () => <Settling open={open} shown={shown} writes onStartAnew={vi.fn()} />;
  renderPage(settling);
  mockMeAs('member');
  expect(await screen.findByRole('button', { name: /^Use this text/ })).toBeInTheDocument();
  await waitFor(() => {
    expect(asked).toContain('/document-policy');
  });
  expect(screen.queryByRole('button', { name: /^Keep this device/ })).not.toBeInTheDocument();
  stop();
});
