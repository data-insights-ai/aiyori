// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { createQueryClient } from '../../../app/queryClient';
import { HomeScreenNotice } from './HomeScreenHint';
import { dismissHint, hintDismissed } from './hintDismissal';

const day = 24 * 60 * 60 * 1000;
const now = Date.UTC(2026, 10, 29);

afterEach(() => {
  vi.restoreAllMocks();
  Reflect.deleteProperty(navigator, 'maxTouchPoints');
});

test('"Not now" hides the hint for 14 days', () => {
  expect(hintDismissed('homeScreen', now)).toBe(false);
  dismissHint('homeScreen', 'later', now);
  expect(hintDismissed('homeScreen', now + 13 * day)).toBe(true);
  expect(hintDismissed('homeScreen', now + 14 * day)).toBe(false);
});

test('"Do not show again" hides it for good', () => {
  dismissHint('homeScreen', 'never', now);
  expect(hintDismissed('homeScreen', now + 3650 * day)).toBe(true);
});

test('without storage the hint shows', () => {
  vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
    throw new Error('blocked');
  });
  expect(hintDismissed('homeScreen', now)).toBe(false);
});

/** Safari on an iPad, which says it is a Mac with a touch screen. */
function asIpadSafari() {
  vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(
    'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15',
  );
  vi.spyOn(navigator, 'platform', 'get').mockReturnValue('MacIntel');
  // jsdom has no touch screen.
  Object.defineProperty(navigator, 'maxTouchPoints', { configurable: true, value: 5 });
}

function renderNotice() {
  return render(
    <QueryClientProvider client={createQueryClient()}>
      <main tabIndex={-1}>
        <HomeScreenNotice />
      </main>
    </QueryClientProvider>,
  );
}

test('on an iPad in Safari the banner offers the steps, and "Not now" puts it away', async () => {
  asIpadSafari();
  renderNotice();
  const hint = await screen.findByRole('region', { name: 'Get Aiyori on your Home Screen' });
  await userEvent.click(within(hint).getByRole('button', { name: 'Show me how' }));
  const sheet = await screen.findByRole('dialog', { name: 'Add Aiyori to your Home Screen' });
  expect(within(sheet).getAllByRole('listitem')[0]).toHaveTextContent(
    'Tap Share in Safari’s toolbar.',
  );
  await userEvent.click(
    within(sheet).getAllByRole('button', { name: 'Done' }).at(-1) as HTMLElement,
  );
  await userEvent.click(within(hint).getByRole('button', { name: 'Not now' }));
  expect(screen.queryByRole('region')).toBeNull();
  expect(screen.getByRole('main')).toHaveFocus();
  expect(hintDismissed('homeScreen')).toBe(true);
});

test('elsewhere the notice does not show', () => {
  renderNotice();
  expect(screen.queryByRole('region')).toBeNull();
});
