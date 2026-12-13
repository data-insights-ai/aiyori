// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type Page } from '@playwright/test';

import { expect, test } from './test';
import { send } from './chat';
import { activityList, openConversation, openDirect } from './navigation';
import { expectAccessible, join } from './passkeys';

/** Ada mentions an assistant, picked by name, in #engineering with a
 * question and returns the messages; prepare runs once the app is up. */
async function mention(
  page: Page,
  assistant: string,
  question: string,
  prepare: () => Promise<void> = () => Promise.resolve(),
) {
  await join(page, 'Ada');
  await prepare();
  await openConversation(page, /^engineering/);
  const composer = page.getByLabel('Message #engineering');
  await composer.pressSequentially(`@${assistant.split(' ')[0] ?? ''}`);
  await page
    .getByRole('listbox', { name: 'People to mention' })
    .getByRole('option', { name: assistant })
    .click();
  await composer.pressSequentially(question);
  await send(page, composer);
  return page.getByRole('feed', { name: 'Messages' });
}

/** Ada asks the Release Helper, a member of #engineering in the mocks, and
 * opens the thread. */
async function ask(page: Page, question: string, prepare?: () => Promise<void>) {
  const messages = await mention(page, 'Release Helper', question, prepare);
  await expect(messages.getByRole('button', { name: '@Release Helper' }).first()).toBeVisible();
  await messages.getByRole('button', { name: '1 reply' }).click();
  return page.getByRole('region', { name: 'Thread' });
}

/** The mock's answers, which a test holds open before they close
 * (src/main.tsx). */
type HeldAnswers = {
  holdMockAnswers: () => void;
  releaseMockAnswers: () => void;
  setMockAnswerPace: (ms: number, inParts: number) => void;
};

/** Holds the answers before they close, streamed in two parts without a
 * pause: held, the test waits for nothing but its own steps; at the
 * demo's pace, word by word, the stream alone took most of an expect's
 * five seconds. */
function holdAnswers(page: Page) {
  return page.evaluate(() => {
    const mock = window as unknown as HeldAnswers;
    mock.setMockAnswerPace(0, 2);
    mock.holdMockAnswers();
  });
}

function releaseAnswers(page: Page) {
  return page.evaluate(() => {
    (window as unknown as HeldAnswers).releaseMockAnswers();
  });
}

test('a mentioned assistant streams its answer into the thread', async ({ page }) => {
  // Held, the answer is still writing however long the steps here take.
  const thread = await ask(page, 'what is left before we deploy?', () => holdAnswers(page));
  const answer = thread
    .getByRole('feed', { name: 'Replies' })
    .getByRole('article', { name: /^Release Helper, assistant/ });
  await expect(answer).toHaveAttribute('aria-busy', 'true');
  await expect(answer.getByText('Ask me again if something is missing.')).toBeVisible();
  await expectAccessible(page);
  await releaseAnswers(page);
  await expect(answer).not.toHaveAttribute('aria-busy');
  await expect(answer.getByRole('status')).toHaveText('Release Helper has answered.');
  await expectAccessible(page);
});

test('an answer that closes while the asker is elsewhere waits in Activity as their thread', async ({
  page,
}) => {
  await ask(page, 'what is left before we deploy?', () => holdAnswers(page));
  const root = new URL(page.url()).searchParams.get('thread') ?? '';
  expect(root).not.toBe('');
  await openConversation(page, /^general/);
  // Released while the thread still shows, the answer would close in it
  // and be read there.
  await expect(page.getByRole('region', { name: 'Thread' })).toHaveCount(0);
  await releaseAnswers(page);
  // The answer is a reply in Ada's thread, which keeps no notification:
  // Activity lists the thread, in the bell's panel at a desk and in the
  // tab on a phone.
  const list = await activityList(page);
  const thread = list.locator(`a[href$="?thread=${root}"]`);
  await expect(thread).toHaveAccessibleName(/^Thread:\s*Thread in #engineering.*1 new/);
  await expect(list.getByRole('link', { name: /replied in a thread/ })).toHaveCount(0);
});

test('a failed call shows why in the thread', async ({ page }) => {
  const thread = await ask(page, '[fake:fail]');
  await expect(thread.getByText(/the AI provider is not available right now/)).toBeVisible();
  await expectAccessible(page);
});

test('an assistant not in the channel says so to the poster, who adds it and asks again', async ({
  page,
}) => {
  // Ada's Research Aid of the mocks is in no channel.
  const messages = await mention(page, 'Research Aid', 'what changed?');
  await expect(
    messages.getByText('Research Aid is not in #engineering and did not answer.'),
  ).toBeVisible();
  await expect(
    page.getByRole('status').filter({ hasText: 'Did not answer: Research Aid.' }),
  ).toBeAttached();
  await expectAccessible(page);
  await messages.getByRole('button', { name: 'Add to #engineering' }).click();
  await messages.getByRole('button', { name: 'Ask Research Aid again' }).click();
  await expect(messages.getByText('Only visible to you')).toHaveCount(0);
  await messages.getByRole('button', { name: '1 reply' }).click();
  await expect(
    page.getByRole('region', { name: 'Thread' }).getByText('Ask me again if something is missing.'),
  ).toBeVisible();
});

test('a direct message with an assistant asks it without a mention', async ({ page }) => {
  await join(page, 'Ada');
  await openDirect(page, 'research', /^Research Aid/);
  const composer = page.getByLabel('Message Research Aid');
  await composer.fill('what changed?');
  await send(page, composer);
  const messages = page.getByRole('feed', { name: 'Messages' });
  await expect(messages.getByText('Ask me again if something is missing.')).toBeVisible();
  await expectAccessible(page);
});
