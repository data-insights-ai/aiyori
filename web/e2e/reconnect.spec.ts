// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from './test';
import { openPlace } from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

const away = (page: import('@playwright/test').Page, now: boolean) =>
  page.evaluate((now) => {
    (window as unknown as { mockServerAway: (now: boolean) => void }).mockServerAway(now);
  }, now);

// The calls made while the server is away fail on purpose.
test.use({ failingRequests: [/\/api\/v1\//] });

// After a drop of the network (a Wi-Fi switch, a VPN) or a restart of the
// server, what the page read meanwhile said "Something went wrong" until
// a reload. It says the server could not be reached, and reads again by
// itself once the connection is back.
test('a page read while the server was away says so and catches up by itself', async ({
  page,
  isMobile,
}) => {
  // The phone's way to Settings (the You tab) has read what Settings
  // needs before the server goes away; reads and texts are the same.
  test.skip(isMobile, 'the desk opens Settings unread');
  await join(page, 'Ada');
  await expect(page.getByRole('navigation', { name: 'Workspace' })).toBeVisible();
  await away(page, true);
  await openPlace(page, 'Settings');
  const unreachable = page.getByRole('alert').filter({
    hasText: 'Aiyori cannot reach the server. It tries again when the connection is back.',
  });
  // The read tries three times more first (1, 2 and 4 s).
  await expect(unreachable.first()).toBeVisible({ timeout: 20_000 });
  await expect(page.getByText('Something went wrong. Please try again.')).toHaveCount(0);
  await expectAccessible(page);

  // The server is back and realtime connects; the browser was online all
  // along, so no online event (nor TanStack's refetch on it) helps.
  await away(page, false);
  await expect(unreachable).toHaveCount(0);
  await expect(page.getByRole('alert')).toHaveCount(0);
});
