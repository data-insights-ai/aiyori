// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { render, screen } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { CustomEmojiImage } from './CustomEmojiImage';
import type { CustomEmoji } from './customEmoji';
import { askForReducedMotion } from '../chat/testing';

const party: CustomEmoji = {
  id: '0193a5b0-0000-7000-8000-000000000001',
  name: 'party',
  contentType: 'image/gif',
  animated: true,
  createdBy: '0193a5b0-0000-7000-8000-000000000002',
  createdAt: '2026-11-27T09:00:00Z',
};

const still = /\/emoji\/party\/image\?still=true&v=/;
const moving = /\/emoji\/party\/image\?v=/;

test('an animated emoji shows its still and plays only while hovered', async () => {
  render(<CustomEmojiImage emoji={party} />);
  const image = screen.getByRole('img', { name: ':party:' });
  expect(image).toHaveAttribute('src', expect.stringMatching(still));
  await userEvent.hover(image);
  expect(image).toHaveAttribute('src', expect.stringMatching(moving));
  await userEvent.unhover(image);
  expect(image).toHaveAttribute('src', expect.stringMatching(still));
});

test('an animated emoji in a button plays while the button has focus', async () => {
  render(
    <button type="button" aria-label="React with :party:">
      <CustomEmojiImage emoji={party} decorative />
    </button>,
  );
  const button = screen.getByRole('button', { name: 'React with :party:' });
  const image = button.querySelector('img');
  expect(image).toHaveAttribute('src', expect.stringMatching(still));
  await userEvent.tab();
  expect(button).toHaveFocus();
  expect(image).toHaveAttribute('src', expect.stringMatching(moving));
  await userEvent.tab();
  expect(image).toHaveAttribute('src', expect.stringMatching(still));
});

test('for readers who ask for reduced motion an emoji never plays', async () => {
  askForReducedMotion();
  render(<CustomEmojiImage emoji={party} />);
  const image = screen.getByRole('img', { name: ':party:' });
  await userEvent.hover(image);
  expect(image).toHaveAttribute('src', expect.stringMatching(still));
});

test('a still emoji has no still to show', () => {
  render(<CustomEmojiImage emoji={{ ...party, animated: false, contentType: 'image/png' }} />);
  expect(screen.getByRole('img', { name: ':party:' })).toHaveAttribute(
    'src',
    expect.stringMatching(moving),
  );
});
