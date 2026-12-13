// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { render, screen } from '@testing-library/react';

import { Collection } from './collection';
import { ItemList } from './listStates';

// A list's empty state, loading line and error stand on the same surface
// as its rows, never beside it: the check every list page relies on.

const states = {
  pending: true,
  error: <p role="alert">It failed</p>,
  empty: { title: 'Nothing here', body: 'Add one.' },
};

test('a collection shows what went wrong, the loading line and its empty state inside its card', () => {
  const { container } = render(<Collection title="Things" {...states} />);
  const card = container.querySelector('.collection');
  expect(card).not.toBeNull();
  expect(card).toContainElement(screen.getByRole('alert'));
  expect(card).toContainElement(screen.getByText('Nothing here'));
  for (const s of screen.getAllByRole('status')) expect(card).toContainElement(s);
});

test('an item list shows them inside its surface, and no empty list', () => {
  const { container } = render(<ItemList label="Things" {...states} />);
  const surface = container.querySelector('.item-surface');
  expect(surface).toContainElement(screen.getByRole('alert'));
  expect(surface).toContainElement(screen.getByText('Nothing here'));
  for (const s of screen.getAllByRole('status')) expect(surface).toContainElement(s);
  expect(screen.queryByRole('list')).toBeNull();
});

test('an item list with rows shows them in its list', () => {
  render(
    <ItemList label="Things">
      <li>One</li>
    </ItemList>,
  );
  expect(screen.getByRole('list', { name: 'Things' })).toHaveTextContent('One');
});
