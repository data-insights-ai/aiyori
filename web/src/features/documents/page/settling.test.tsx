// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// What a person is told before they let go of someone's changes.
import { screen, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { general, renderPage } from '../../chat/testing';
import { engineOf } from '../../encryption/engineClient';
import { ada, bob } from '../../encryption/testing';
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
