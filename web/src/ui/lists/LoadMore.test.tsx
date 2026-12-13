// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { render, screen } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { scrollToEnds } from '../../test/intersection';
import { AutoLoad, type Pages } from './LoadMore';

const pages = (over: Partial<Pages>): Pages => ({
  hasNextPage: true,
  isFetchingNextPage: false,
  isFetchNextPageError: false,
  fetchNextPage: vi.fn(() => Promise.resolve()),
  ...over,
});

test('the end in view loads the next page, and the status says so while it loads', () => {
  const list = pages({});
  const { rerender } = render(<AutoLoad list={list} />);
  scrollToEnds();
  expect(list.fetchNextPage).toHaveBeenCalledTimes(1);
  rerender(<AutoLoad list={{ ...list, isFetchingNextPage: true }} />);
  expect(screen.getByRole('status')).toHaveTextContent('Loading more…');
});

test('a page that did not arrive is not asked for again until Try again', async () => {
  const list = pages({ isFetchNextPageError: true });
  render(<AutoLoad list={list} />);
  scrollToEnds();
  expect(list.fetchNextPage).not.toHaveBeenCalled();
  expect(screen.getByRole('alert')).toHaveTextContent('The next entries did not load.');
  await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
  expect(list.fetchNextPage).toHaveBeenCalledTimes(1);
});
