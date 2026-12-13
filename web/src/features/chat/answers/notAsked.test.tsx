// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { setMockAnswerPace } from '../../assistant/mocks/answers';
import { assistantAccounts, mockReleaseHelper } from '../../assistant/mocks/assistants';
import { engineering, renderChat, send } from '../testing';

beforeEach(() => {
  setMockAnswerPace(0, 2);
});

// Ada's own Research Aid, which is in no channel.
const researchAid = () =>
  assistantAccounts().find((a) => a.displayName === 'Research Aid')?.id ?? '';

async function post(text: string, prepare = () => {}) {
  renderChat(`/channels/${engineering}`);
  prepare();
  const composer = await screen.findByLabelText('Message #engineering');
  await send(composer, text);
  return within(await screen.findByRole('feed', { name: 'Messages' }));
}

test('an assistant that is not in the channel says so to the poster, who adds it and asks again', async () => {
  const feed = await post(`<@${researchAid()}> what changed?`);
  expect(
    await feed.findByText('Research Aid is not in #engineering and did not answer.'),
  ).toBeInTheDocument();
  expect(feed.getByText('Only visible to you')).toBeInTheDocument();
  expect(screen.getByText(/^Did not answer: Research Aid\./)).toHaveAttribute('role', 'status');
  await userEvent.click(feed.getByRole('button', { name: 'Add to #engineering' }));
  expect(await feed.findByText('Research Aid is now in #engineering.')).toBeInTheDocument();
  await userEvent.click(feed.getByRole('button', { name: 'Ask Research Aid again' }));
  // Its answer opens the thread; how it reads there is answers.test.tsx's.
  expect(await feed.findByRole('button', { name: '1 reply' })).toBeInTheDocument();
  expect(feed.queryByText('Only visible to you')).toBeNull();
});

test('a disabled assistant says so instead of staying silent, until dismissed', async () => {
  const feed = await post(`<@${mockReleaseHelper()?.id ?? ''}> hello`, () => {
    const helper = mockReleaseHelper();
    if (helper) helper.disabled = true;
  });
  expect(await feed.findByText('An assistant is disabled and did not answer.')).toBeInTheDocument();
  expect(feed.queryByRole('button', { name: 'Add to #engineering' })).toBeNull();
  await userEvent.click(feed.getByRole('button', { name: 'Dismiss' }));
  expect(feed.queryByText('Only visible to you')).toBeNull();
});
