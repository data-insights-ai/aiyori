// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';

import type { components } from '../../../api/schema.gen';
import { createQueryClient } from '../../../app/queryClient';
import { waitingKeys } from '../../notify';
import { AnswerBody } from './AnswerBody';

// What a waiting answer shows comes from chat and the assistant feature's
// answer parts together (slot answerParts), installed as in the app: the
// person's review alone, the waiting line with the call to confirm, or
// the sandbox alone.

type Answer = NonNullable<components['schemas']['Message']['answer']>;

const pendingCall: components['schemas']['AssistantConfirmation'] = {
  id: 'k1',
  assistantId: 'a1',
  channelId: 'c1',
  replyId: 'r1',
  tool: 'react',
  input: { message: 'm1', emoji: '👍' },
  callHash: '0'.repeat(64),
  target: 'messages/m1',
  readsChannel: false,
  readGranted: false,
  state: 'pending',
  createdAt: '2026-11-28T09:00:00Z',
  expiresAt: '2026-11-29T09:00:00Z',
};

function renderWaiting(answer: Answer) {
  const client = createQueryClient();
  client.setQueryData(waitingKeys.list('toolCall'), [
    {
      id: pendingCall.id,
      kind: 'toolCall',
      proposedBy: pendingCall.assistantId,
      createdAt: pendingCall.createdAt,
      decidable: true,
      details: pendingCall,
    },
  ]);
  render(
    <AnswerBody
      id="r1"
      channelId="c1"
      createdAt="2026-11-28T09:00:00Z"
      author="Release Helper"
      answer={answer}
      text=""
    />,
    {
      wrapper: ({ children }) => (
        <QueryClientProvider client={client}>{children}</QueryClientProvider>
      ),
    },
  );
}

const waitingLine = 'Release Helper is waiting for the person who asked';
const reviewLine = 'Release Helper is waiting for the person who asked to review its answer';
const confirmLine = /Release Helper wants to react with 👍 to a message here\./;

test('an answer waiting for review shows the review alone: no waiting line, no call to confirm', async () => {
  renderWaiting({ state: 'waiting', waitingFor: 'review', forId: 'someone-else', steps: [] });
  expect(await screen.findByText(reviewLine)).toBeInTheDocument();
  expect(screen.queryByText(waitingLine)).toBeNull();
  expect(screen.queryByText(confirmLine)).toBeNull();
});

test('an answer waiting for a confirmation shows the waiting line and the call to confirm', async () => {
  renderWaiting({
    state: 'waiting',
    waitingFor: 'confirmation',
    forId: 'someone-else',
    steps: [],
  });
  expect(await screen.findByText(confirmLine)).toBeInTheDocument();
  expect(screen.getByText(waitingLine)).toBeInTheDocument();
  expect(screen.queryByText(reviewLine)).toBeNull();
});

test('an answer waiting for a sandbox shows neither the review nor the call to confirm', () => {
  renderWaiting({ state: 'waiting', waitingFor: 'sandbox', steps: [] });
  expect(screen.getByText('Release Helper is running a script')).toBeInTheDocument();
  expect(screen.queryByText(waitingLine)).toBeNull();
  expect(screen.queryByText(reviewLine)).toBeNull();
  expect(screen.queryByText(confirmLine)).toBeNull();
});
