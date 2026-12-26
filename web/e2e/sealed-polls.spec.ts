// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A sealed poll in an encrypted channel in a real browser: the crypto
// worker seals the question, the options and the vote, and opens and
// tallies the ballot back on this device. Two devices tallying alike run
// in src/features/encryption/polls/sealedPoll.test.tsx: the mock server
// lives in one page.
import type { Page } from '@playwright/test';

import { expect, test } from './test';
import { startPoll } from './chat';
import { allowEncryptedChannels, createEncryptedChannel, setUpKeys } from './encrypted';
import { conversations } from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

/** Ada in an encrypted channel of hers. */
async function inVault(page: Page) {
  await join(page, 'Ada');
  await conversations(page);
  await allowEncryptedChannels(page);
  await setUpKeys(page);
  await createEncryptedChannel(page, 'vault');
}

test('a poll in an encrypted channel is sealed, voted on and tallied on the device', async ({
  page,
}) => {
  await inVault(page);

  const poll = await startPoll(page, 'Where do we meet?', ['Vienna', 'Graz']);
  await poll.getByRole('radio', { name: 'Graz' }).check();
  await poll.getByRole('button', { name: 'Vote' }).click();
  await expect(poll.getByRole('status')).toContainText('You voted for Graz.');
  await expect(poll.getByRole('status')).toContainText('1 person voted.');
  await expect(poll.getByText('1 of 1 votes, 100%', { exact: true })).toBeVisible();
  await expect(poll.getByText('Chosen by Ada')).toBeVisible();
  await expectAccessible(page);
});

// The ballot goes from a minute to an hour later by the worker's own
// clock, which a test cannot move: the sending and the count run in
// src/features/encryption/polls/anonymousSealedPoll.test.tsx.
test('an anonymous poll in an encrypted channel closes at a set time, and a vote is not sent as it is cast', async ({
  page,
}) => {
  await inVault(page);
  const ballots: string[] = [];
  page.on('request', (r) => {
    if (r.url().endsWith('/anonymous-ballots')) ballots.push(r.url());
  });
  const poll = await startPoll(page, 'Do we move?', ['Yes', 'No'], async (dialog) => {
    const closes = dialog.getByRole('checkbox', { name: 'Close at a set time' });
    await expect(closes).not.toBeChecked();
    await dialog.getByRole('radio', { name: 'Anonymous' }).check();
    await expect(closes).toBeChecked();
    await expect(closes).toBeDisabled();
    await expectAccessible(page);
  });
  await expect(poll.getByRole('button', { name: 'Close poll' })).toBeHidden();
  await poll.getByRole('radio', { name: 'No' }).check();
  await poll.getByRole('button', { name: 'Vote' }).click();
  await expect(poll.getByRole('status')).toContainText('You voted for No.');
  await expect(poll.getByRole('status')).toContainText('goes to the server by itself');
  await expect(poll.getByRole('status')).toContainText('Nobody sees a count');
  expect(ballots).toEqual([]);
  await expectAccessible(page);
});
