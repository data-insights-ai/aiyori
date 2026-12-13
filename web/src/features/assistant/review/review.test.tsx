// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { createQueryClient } from '../../../app/queryClient';
import { mockAccounts } from '../../identity/mocks/identity';
import { http } from '../../../mocks/http';
import { server } from '../../../mocks/server';
import type { AnswerPreview } from './reviewQueries';
import { KeptAnswer, ReviewAnswer } from './ReviewAnswer';

const held: AnswerPreview = {
  answerId: '01900000-0000-7000-8000-000000000004',
  assistantId: '01900000-0000-7000-8000-000000000002',
  channelId: '01900000-0000-7000-8000-000000000003',
  text: 'The offer is 40 seats. [Acme offer](https://docs.google.com/document/d/acme/edit)',
  textHash: 'b'.repeat(64),
  createdAt: '2026-12-02T09:00:00Z',
};

const ada = mockAccounts()[0];
if (!ada) throw new Error('the mock has Ada');

beforeEach(() => {
  server.use(http.get('/me', ({ response }) => response(200).json(ada)));
});

const plain = (text: string) => <p>{text}</p>;

function wrap(ui: React.ReactNode) {
  return render(<QueryClientProvider client={createQueryClient()}>{ui}</QueryClientProvider>);
}

test('the person who asked reads the held answer with its sources and posts exactly that text', async () => {
  const decided: { post: boolean; textHash: string }[] = [];
  server.use(
    http.get('/assistant-answers/{answerId}/preview', ({ response }) => response(200).json(held)),
    http.put('/assistant-answers/{answerId}/preview/decision', async ({ request, response }) => {
      const body = await request.json();
      decided.push(body);
      return response(200).json({ ...held, decision: 'posted', decidedAt: held.createdAt });
    }),
  );
  wrap(
    <ReviewAnswer
      answerId={held.answerId}
      forId={ada.id}
      author="Helper"
      channel="sales"
      render={plain}
    />,
  );
  expect(await screen.findByText(held.text)).toBeInTheDocument();
  expect(screen.getByRole('region', { name: 'Only you see this answer' })).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Keep private' })).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Post to #sales' }));
  await waitFor(() => {
    expect(decided).toEqual([{ post: true, textHash: held.textHash }]);
  });
});

test('everyone else reads only that the answer waits for its person', () => {
  wrap(
    <ReviewAnswer
      answerId={held.answerId}
      forId="01900000-0000-7000-8000-0000000000ff"
      author="Helper"
      channel="sales"
      render={plain}
    />,
  );
  expect(
    screen.getByText('Helper is waiting for the person who asked to review its answer'),
  ).toBeInTheDocument();
  expect(screen.queryByRole('button')).not.toBeInTheDocument();
});

test('a kept answer opens again for its person only', async () => {
  server.use(
    http.get('/assistant-answers/{answerId}/preview', ({ response }) =>
      response(200).json({ ...held, decision: 'private', decidedAt: held.createdAt }),
    ),
  );
  wrap(<KeptAnswer answerId={held.answerId} forId={ada.id} render={plain} />);
  await userEvent.click(await screen.findByText('Show the answer only you see'));
  expect(screen.getByText(held.text)).toBeVisible();
});
