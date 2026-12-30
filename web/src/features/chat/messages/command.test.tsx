// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { seededAccount } from '../../integrations/mocks/integrationAccounts';
import type { Message } from '..';
import { mockAccounts } from '../../identity/mocks/identity';
import { addMessage, state } from '../mocks/chatState';
import { renderPage } from '../testing';
import { MessageItem } from '.';

function shown(change: Partial<Message> = {}) {
  const channel = state.channels.find((c) => c.name === 'general')?.id ?? '';
  const workflow = seededAccount('Deploy bot').id;
  const message = {
    ...addMessage(channel, workflow, 'Answer this request: {{trigger.text}}', {
      command: {
        userId: mockAccounts()[1]?.id ?? '',
        text: '/ask-grok find a title',
        workflowName: 'Ask Grok',
      },
    }),
    ...change,
  };
  renderPage(() => (
    <ul>
      <MessageItem message={message} mine={false} continued={false} />
    </ul>
  ));
}

test('a command shows as typed under the name of who typed it, the question folded', async () => {
  shown();
  expect(await screen.findByText('/ask-grok find a title')).toBeInTheDocument();
  expect(
    await screen.findByRole('listitem', { name: /^Bob, by workflow Ask Grok, at/ }),
  ).toBeInTheDocument();
  const question = screen.getByText(/Answer this request/);
  expect(question).not.toBeVisible();
  await userEvent.click(screen.getByText('What the workflow asked'));
  expect(question).toBeVisible();
});

test('a deleted command shows neither who typed it nor what', async () => {
  shown({ deleted: true });
  expect(await screen.findByRole('listitem', { name: /^Deploy bot/ })).toBeInTheDocument();
  expect(screen.queryByText(/find a title/)).not.toBeInTheDocument();
});

test('a sealed message is its sender’s, whoever the server says typed it', async () => {
  shown({ ciphertext: 'c2VhbGVk' });
  expect(await screen.findByRole('listitem', { name: /^Deploy bot/ })).toBeInTheDocument();
  expect(screen.queryByText(/find a title/)).not.toBeInTheDocument();
});
