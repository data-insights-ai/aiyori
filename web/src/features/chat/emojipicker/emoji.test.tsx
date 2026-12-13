// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { createQueryClient } from '../../../app/queryClient';
import { Markdown } from '../markdown/Markdown';
import { emojiAt } from '../composer/completion/useEmojiList';
import { general, renderChat } from '../testing';
import { emoticonEmoji, emoticonPattern } from './emoticons';

const faces = (text: string) =>
  [...text.matchAll(emoticonPattern)].map((m) => emoticonEmoji(m.groups?.face ?? ''));

test('emoticons count only as words of their own', () => {
  expect(faces(':) hi ;-) <3 :D, :P! </3')).toEqual(['🙂', '😉', '❤️', '😄', '😛', '💔']);
  expect(faces('see https://example.org or a:)b')).toEqual([]);
});

test('`:` and two letters before the caret is a short code to complete', () => {
  expect(emojiAt('hi :sm', 6)).toEqual({ start: 3, query: 'sm' });
  expect(emojiAt(':+1', 3)).toEqual({ start: 0, query: '+1' });
  expect(emojiAt('hi :s', 5)).toBeUndefined();
  expect(emojiAt('at 10:30', 8)).toBeUndefined();
});

test('short codes and emoticons in a message show as emoji; code keeps them', async () => {
  render(
    <QueryClientProvider client={createQueryClient()}>
      <Markdown id="m1" text={'Ship it :tada: :+1: :) and `:tada:` :nonsense:'} />
    </QueryClientProvider>,
  );
  expect(await screen.findByRole('img', { name: ':tada:' })).toHaveTextContent('🎉');
  expect(screen.getByRole('img', { name: ':+1:' })).toHaveTextContent('👍');
  expect(screen.getByText(/🙂/)).toBeInTheDocument();
  expect(screen.getByText(':tada:').tagName).toBe('CODE');
  expect(screen.getByText(':nonsense:')).toBeInTheDocument();
});

test('typing `:` and a short code offers the emoji; Enter writes it', async () => {
  renderChat(`/channels/${general}`);
  const composer = await screen.findByLabelText('Message #general');
  await userEvent.type(composer, 'nice :thumbs');
  const list = await screen.findByRole('listbox', { name: 'Emoji' });
  await waitFor(() => {
    expect(within(list).getAllByRole('option')[0]).toHaveTextContent(':thumbsup:');
  });
  expect(composer).toHaveAttribute('aria-activedescendant');
  await userEvent.keyboard('{Enter}');
  expect(composer).toHaveTextContent('nice 👍');
  expect(screen.queryByRole('listbox', { name: 'Emoji' })).toBeNull();
});
