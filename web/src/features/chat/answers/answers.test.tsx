// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { createQueryClient } from '../../../app/queryClient';
import {
  mockAnswer,
  mockBrowse,
  mockReact,
  holdMockAnswers,
  releaseMockAnswers,
  setMockAnswerPace,
} from '../../assistant/mocks/answers';
import { mockPersonal } from '../../assistant/mocks/answerPreviews';
import { state, viewChannel } from '../mocks/chatState';
import { assistantAccounts, mockReleaseHelper } from '../../assistant/mocks/assistants';
import { server } from '../../../mocks/server';
import { AnswerBody } from './AnswerBody';
import { DirectRoute } from '../conversation/DirectRoute';
import { askInThread, chatPages, offersMessageAction, renderChat, send } from '../testing';

beforeEach(() => {
  setMockAnswerPace(0, 2);
});

const helper = () => mockReleaseHelper()?.id ?? '';

const ask = askInThread;

// refuse refuses the call asking shows, and the answer goes on without it.
async function refuse(thread: Awaited<ReturnType<typeof ask>>, asking: HTMLElement) {
  await userEvent.click(within(asking).getByRole('button', { name: 'Refuse' }));
  expect(await thread.findByText(mockAnswer.split('\n').at(-1) ?? '')).toBeInTheDocument();
}

test('a mentioned assistant answers in the thread of the message', async () => {
  const thread = await ask(`<@${helper()}> what is left before the deploy?`);
  expect(
    await thread.findByText('Happy to help. Here is what I read in this thread:'),
  ).toBeInTheDocument();
  expect(thread.getAllByText('@Release Helper')[0]).toHaveClass('mention');
  expect(await thread.findByText(mockAnswer.split('\n').at(-1) ?? '')).toBeInTheDocument();
});

test('the streaming text stays out of the screen reader until the answer is complete', () => {
  const props = {
    id: 'r1',
    channelId: 'c1',
    createdAt: '2026-11-28T09:00:00Z',
    author: 'Release Helper',
    text: 'Half an ans',
  };
  const client = createQueryClient();
  const { rerender } = render(<AnswerBody {...props} answer={{ state: 'writing', steps: [] }} />, {
    wrapper: ({ children }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  });
  expect(screen.getByText('Release Helper is answering')).toBeInTheDocument();
  expect(screen.getByText('Half an ans').closest('[aria-hidden="true"]')).not.toBeNull();
  expect(screen.getByRole('status')).toBeEmptyDOMElement();
  rerender(<AnswerBody {...props} text="Half an answer." answer={{ state: 'done', steps: [] }} />);
  expect(screen.getByRole('status')).toHaveTextContent('Release Helper has answered.');
  expect(screen.getByText('Half an answer.').closest('[aria-hidden="true"]')).toBeNull();
});

test("a failed call shows why, in the reader's language", () => {
  render(
    <AnswerBody
      id="r1"
      channelId="c1"
      createdAt="2026-11-28T09:00:00Z"
      author="Helper"
      text=""
      answer={{ state: 'failed', problem: 'unavailable', steps: [] }}
    />,
  );
  expect(screen.getByText(/the AI provider is not available right now/)).toBeInTheDocument();
});

test('an answer waiting for a sandbox shows its place in the queue, then that the script runs, and asks no confirmation', () => {
  const props = {
    id: 'r1',
    channelId: 'c1',
    createdAt: '2026-11-28T09:00:00Z',
    author: 'Release Helper',
    text: '',
  };
  const client = createQueryClient();
  const { rerender } = render(
    <AnswerBody
      {...props}
      answer={{ state: 'waiting', waitingFor: 'sandbox', place: 2, steps: [] }}
    />,
    {
      wrapper: ({ children }) => (
        <QueryClientProvider client={client}>{children}</QueryClientProvider>
      ),
    },
  );
  expect(
    screen.getByText(
      'Release Helper is waiting for a sandbox to run a script: place 2 in the queue',
    ),
  ).toBeInTheDocument();
  expect(screen.queryByRole('button')).toBeNull();
  rerender(
    <AnswerBody {...props} answer={{ state: 'waiting', waitingFor: 'sandbox', steps: [] }} />,
  );
  expect(screen.getByText('Release Helper is running a script')).toBeInTheDocument();
});

test('an admin can delete an answer that hangs', async () => {
  setMockAnswerPace(60_000);
  const thread = await ask(`<@${helper()}> hello`);
  const reply = await thread.findByRole('article', { name: /^Release Helper, assistant/ });
  expect(await offersMessageAction(reply, 'Delete')).toBe(true);
  expect(await offersMessageAction(reply, 'Edit')).toBe(false);
});

test('in a direct conversation with an assistant every message asks it, answered in the conversation', async () => {
  const researchAid = assistantAccounts().find((a) => a.displayName === 'Research Aid')?.id ?? '';
  renderChat(`/direct/${researchAid}`, [
    ...chatPages,
    { path: '/direct/$userId', component: DirectRoute },
  ]);
  const composer = await screen.findByLabelText('Message Research Aid');
  await send(composer, 'what changed?');
  const feed = within(await screen.findByRole('feed', { name: 'Messages' }));
  expect(await feed.findByText(mockAnswer.split('\n').at(-1) ?? '')).toBeInTheDocument();
  expect(feed.queryByRole('button', { name: '1 reply' })).toBeNull();
});

test('an answer streaming in a direct conversation refetches only itself, not the page', async () => {
  // Word by word: what is counted is many updates of one answer.
  setMockAnswerPace(0);
  const researchAid = assistantAccounts().find((a) => a.displayName === 'Research Aid')?.id ?? '';
  const requests: string[] = [];
  const count = ({ request }: { request: Request }) => {
    if (request.method === 'GET') requests.push(new URL(request.url).pathname);
  };
  server.events.on('request:start', count);
  try {
    renderChat(`/direct/${researchAid}`, [
      ...chatPages,
      { path: '/direct/$userId', component: DirectRoute },
    ]);
    const composer = await screen.findByLabelText('Message Research Aid');
    requests.length = 0;
    await send(composer, 'what changed?');
    const feed = within(await screen.findByRole('feed', { name: 'Messages' }));
    expect(await feed.findByText(mockAnswer.split('\n').at(-1) ?? '')).toBeInTheDocument();
  } finally {
    server.events.removeListener('request:start', count);
  }
  const pages = requests.filter((p) => /^\/api\/v1\/channels\/[^/]+\/messages$/.test(p));
  const single = requests.filter((p) => /^\/api\/v1\/messages\/[^/]+$/.test(p));
  // The post and the reply's message.posted fetch the newest page; every
  // flush after that fetches the answer alone.
  expect(pages.length).toBeLessThanOrEqual(3);
  expect(single.length).toBeGreaterThan(10);
});

test('an answer waits for the person who asked to confirm a tool call, then goes on', async () => {
  const thread = await ask(`<@${helper()}> please react ${mockReact}`);
  const asking = await thread.findByRole('group', {
    name: 'Release Helper wants to react with 👍 to a message here.',
  });
  expect(
    thread.getByText('Release Helper is waiting for the person who asked'),
  ).toBeInTheDocument();
  await userEvent.click(within(asking).getByRole('button', { name: 'Confirm' }));
  expect(await thread.findByText(mockAnswer.split('\n').at(-1) ?? '')).toBeInTheDocument();
  expect(thread.queryByRole('group', { name: /wants to react/ })).toBeNull();
});

test('a refused call lets the answer go on without it', async () => {
  const thread = await ask(`<@${helper()}> please react ${mockReact}`);
  const asking = await thread.findByRole('group', { name: /wants to react/ });
  await refuse(thread, asking);
});

test('a browser call shows the person every URL and text before it runs', async () => {
  const thread = await ask(`<@${helper()}> search the news ${mockBrowse}`);
  const asking = await thread.findByRole('group', { name: /wants to use a browser/ });
  expect(within(asking).getByText('Open https://example.com/news')).toBeInTheDocument();
  expect(within(asking).getByText('Type "quarterly report" into Search')).toBeInTheDocument();
  await refuse(thread, asking);
});

test('the person who asked rates a done answer, gives a reason and takes the rating back', async () => {
  const thread = await ask(`<@${helper()}> what is left before the deploy?`);
  const rating = await thread.findByRole('group', {
    name: 'Did the answer of Release Helper help?',
  });
  const helpful = within(rating).getByRole('button', { name: 'Helpful' });
  await userEvent.click(helpful);
  await vi.waitFor(() => {
    expect(helpful).toHaveAttribute('aria-pressed', 'true');
  });
  const unhelpful = within(rating).getByRole('button', { name: 'Not helpful' });
  await userEvent.click(unhelpful);
  const reason = await within(rating).findByLabelText('Why not?');
  await userEvent.selectOptions(reason, 'Unclear');
  await vi.waitFor(() => {
    expect(within(rating).getByLabelText('Why not?')).toHaveValue('unclear');
  });
  await userEvent.click(unhelpful);
  await vi.waitFor(() => {
    expect(within(rating).queryByLabelText('Why not?')).not.toBeInTheDocument();
  });
  expect(helpful).toHaveAttribute('aria-pressed', 'false');
  expect(unhelpful).toHaveAttribute('aria-pressed', 'false');
});

/** The direct conversation with Research Aid and its answer, from the mock. */
function researchAidAnswer() {
  const researchAid = assistantAccounts().find((a) => a.displayName === 'Research Aid')?.id ?? '';
  const answer = state.messages.find((m) => m.authorId === researchAid);
  const dm = state.channels.find((c) => c.id === answer?.channelId);
  return { researchAid, answer, unread: dm ? (viewChannel(dm, true).unreadCount ?? 0) : -1 };
}

/** Asks Research Aid in the direct conversation with it, which stays open;
 * returns its feed. */
async function askResearchAid() {
  renderChat(`/direct/${researchAidAnswer().researchAid}`, [
    ...chatPages,
    { path: '/direct/$userId', component: DirectRoute },
  ]);
  await send(await screen.findByLabelText('Message Research Aid'), 'what changed?');
  return within(await screen.findByRole('feed', { name: 'Messages' }));
}

// An answer is posted empty, so the open conversation read past it as it
// opened; it marks the conversation again when the answer closes.
test('an answer finishing in the open conversation leaves nothing unread', async () => {
  setMockAnswerPace(20, 2);
  const feed = await askResearchAid();
  expect(await feed.findByText(mockAnswer.split('\n').at(-1) ?? '')).toBeInTheDocument();
  await waitFor(() => {
    const { answer, unread } = researchAidAnswer();
    expect(answer?.answer?.closedAt).toBeDefined();
    expect(unread).toBe(0);
  });
});

// Who left before the answer closed finds it unread, as Activity lists it.
test('an answer finishing after the person left is unread', async () => {
  holdMockAnswers();
  const feed = await askResearchAid();
  await feed.findByRole('article', { name: /^Research Aid, assistant/ });
  await waitFor(() => {
    expect(researchAidAnswer().unread).toBe(0);
  });
  cleanup();
  releaseMockAnswers();
  await waitFor(() => {
    expect(researchAidAnswer().unread).toBe(1);
  });
});

test('an answer that read the asker’s Drive waits for them, and a kept one reads as theirs, unrated', async () => {
  const thread = await ask(`<@${helper()}> what did Acme offer? ${mockPersonal}`);
  expect(await thread.findByText(/The offer for Acme is/)).toBeInTheDocument();
  await userEvent.click(thread.getByRole('button', { name: 'Keep private' }));
  expect(
    await thread.findByText('Only you see this answer; you kept it private.'),
  ).toBeInTheDocument();
  expect(thread.queryByRole('button', { name: 'Helpful' })).toBeNull();
});
