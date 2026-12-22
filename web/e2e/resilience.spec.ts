// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from './test';
import { send } from './chat';
import { openActivity, openConversation } from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

// The inbox's answer breaks on purpose; its boundary reports the error.
test.use({ failingParts: [/reading 'map'/] });

test('a feature that cannot read the server fails alone, and the app stays usable', async ({
  page,
}) => {
  await join(page, 'Ada');
  // The inbox has answered once: the bell, or the Activity tab, counts it.
  await expect(
    page
      .getByRole('button', { name: /^Activity, \d+ to do$/ })
      .or(page.getByRole('link', { name: /^Activity \d+ to do$/ })),
  ).toBeVisible();
  // The signed-in pages follow the person's topic; the phone's start
  // screen leaves that to the server, which the mock does not play.
  await openActivity(page);
  // A server of a newer release, as v0.1.33's page met v0.1.34's API.
  await page.evaluate(() => {
    (window as unknown as { mockUnreadableInbox: () => void }).mockUnreadableInbox();
  });
  // In the page's place, Activity, which reads the inbox.
  const failed = page
    .getByRole('main')
    .getByRole('alert')
    .filter({ hasText: 'This part could not be shown' });
  await expect(failed.first()).toBeVisible();
  await expect(failed.first().getByRole('button', { name: 'Reload' })).toBeVisible();
  // The operators learn of it: the boundary reported the failure, the
  // error's name and message, never what the page showed.
  await expect
    .poll(() =>
      page.evaluate(() =>
        (window as unknown as { mockClientErrors: () => { kind: string; message?: string }[] })
          .mockClientErrors()
          .filter((r) => r.kind === 'boundary')
          .map((r) => r.message),
      ),
    )
    .toContainEqual(expect.stringContaining("reading 'map'"));
  await expectAccessible(page);

  await openConversation(page, /^general/);
  await expect(page.getByRole('heading', { name: '#general', level: 1 })).toBeVisible();
  const composer = page.getByLabel('Message #general');
  await composer.fill('Still here');
  await send(page, composer);
  await expect(
    page.getByRole('feed', { name: 'Messages' }).getByText('Still here', { exact: true }),
  ).toBeVisible();
});
