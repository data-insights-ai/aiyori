// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { act, screen, within } from '@testing-library/react';

import { chatPages, general, renderChat } from '../../chat/testing';
import { mockAccounts } from '../../identity/mocks/identity';
import { addProposal } from '../../scheduledmessages/mocks';
import { addAsk } from '../../workflows/mocks';
import { addProposalSource } from '../mocks/proposals';
import { WaitingForYou } from './WaitingForYou';

const agent = () => {
  const account = mockAccounts()[1];
  if (!account) throw new Error('the mocks know a second account');
  return account;
};

test('what waits for the person is counted and listed oldest first, each kind by its feature, live', async () => {
  renderChat(`/channels/${general}`, chatPages, () => <WaitingForYou />);
  act(() => {
    addProposal({ accountId: agent().id, channelId: general, markdown: 'We ship on Friday.' });
    addAsk({ accountId: agent().id, channelId: general, messageId: 'm-ask' });
  });
  const ask = await screen.findByRole('region', { name: /asks you in/ });
  const waiting = screen.getByRole('region', { name: /^Waiting for you \d+ items$/ });
  const items = within(waiting).getAllByRole('region');
  expect(waiting).toHaveAccessibleName(`Waiting for you ${String(items.length)} items`);
  // Among what the other features' mocks hold, the older comes first.
  const labels = items.map((r) => r.getAttribute('aria-label') ?? '');
  const message = labels.findIndex((l) => l.includes('proposes a message in'));
  expect(message).toBeGreaterThanOrEqual(0);
  expect(message).toBeLessThan(labels.indexOf(ask.getAttribute('aria-label') ?? ''));
  // A workflow's question is answered on its message, not here.
  expect(within(ask).getByRole('link', { name: 'Answer on the message' })).toHaveAttribute(
    'href',
    expect.stringContaining('message=m-ask'),
  );
});

test('a kind no feature shows is left out, as the contract asks of a client', async () => {
  addProposalSource({
    kinds: ['workflow'],
    list: () => [
      {
        id: 'w1',
        kind: 'workflow',
        proposedBy: agent().id,
        createdAt: '2026-12-01T09:00:00Z',
        decidable: true,
        details: {},
      },
    ],
    accept: () => ({ details: {} }),
    reject: () => undefined,
  });
  renderChat(`/channels/${general}`, chatPages, () => <WaitingForYou />);
  act(() => {
    addAsk({ accountId: agent().id, channelId: general, messageId: 'm-ask' });
  });
  await screen.findByRole('region', { name: /asks you in/ });
  const waiting = screen.getByRole('region', { name: /^Waiting for you/ });
  const items = within(waiting).getAllByRole('region');
  expect(waiting).toHaveAccessibleName(`Waiting for you ${String(items.length)} items`);
  addProposalSource({
    kinds: ['workflow'],
    list: () => [],
    accept: () => ({ details: {} }),
    reject: () => undefined,
  });
});
