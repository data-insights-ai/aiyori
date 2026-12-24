// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { act, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { state as chat } from '../../chat/mocks/chatState';
import { general, renderChat } from '../../chat/testing';
import { mockAccounts } from '../../identity/mocks/identity';
import { mockCommitFrom, mockDocument, mockTextOf } from '../mocks/documents';
import { documentPage } from '../testing';

const bob = () => mockAccounts()[1]?.id ?? '';
const typed = (pos: number, text: string) => ({
  stepType: 'replace',
  from: pos,
  to: pos,
  slice: { content: [{ type: 'text', text }] },
});

async function opened(text = 'First words') {
  const document = mockDocument(general, 'Plan', bob(), {
    type: 'doc',
    content: [{ type: 'paragraph', ...(text !== '' && { content: [{ type: 'text', text }] }) }],
  });
  const router = renderChat(`/channels/${general}/documents/${document.id}`, [documentPage]);
  const field = await screen.findByRole('textbox', { name: 'Text of Plan' });
  return { document, field, router };
}

/** The words of the text that are marked as commented. */
const marked = (field: HTMLElement) =>
  [...field.querySelectorAll('[data-comment]')].map((e) => e.textContent).join('');

test('a comment is a reply in the thread and stays on its words', async () => {
  const { document, field } = await opened();
  await userEvent.click(field);
  await userEvent.click(screen.getByRole('button', { name: 'Comment on the selection' }));
  const dialog = await screen.findByRole('dialog', { name: 'Comment on the text' });
  // Without a selection it is about the paragraph.
  expect(within(dialog).getByText('First words')).toBeInTheDocument();
  await userEvent.click(await within(dialog).findByRole('textbox', { name: 'Comment' }));
  await userEvent.paste('Which ones?');
  await userEvent.click(within(dialog).getByRole('button', { name: 'Post comment' }));

  const thread = await screen.findByRole('region', { name: 'Thread' });
  expect(await within(thread).findByText('Which ones?')).toBeInTheDocument();
  expect(
    await within(thread).findByRole('link', { name: 'Show in the document: First words' }),
  ).toBeInTheDocument();
  expect(chat.messages.at(-1)?.threadRootId).toBe(document.messageId);

  await act(() => mockCommitFrom(bob(), document.id, [typed(1, 'My ')]));
  await waitFor(() => {
    expect(field).toHaveTextContent('My First words');
  });
  expect(marked(field)).toBe('First words');
});

test('a click on commented words opens the comment, and one whose words are gone says so', async () => {
  const { document, field } = await opened();
  await fetch(`/api/v1/channel-documents/${document.id}/comments`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ markdown: 'Hm?', version: 0, range: { from: 1, to: 6 } }),
  });
  await waitFor(() => {
    expect(marked(field)).toBe('First');
  });
  await userEvent.click(within(field).getByText('First'));
  const thread = await screen.findByRole('region', { name: 'Thread' });
  expect(await within(thread).findByText('Hm?')).toBeInTheDocument();

  await userEvent.click(within(thread).getByRole('button', { name: 'Close' }));
  await act(() => mockCommitFrom(bob(), document.id, [{ stepType: 'replace', from: 1, to: 7 }]));
  await waitFor(() => {
    expect(marked(field)).toBe('');
  });
  await userEvent.click(screen.getByRole('button', { name: 'Comments' }));
  expect(await screen.findByText('The words this was about were deleted.')).toBeInTheDocument();
});

test('a mention among commented words reads as its name', async () => {
  const document = mockDocument(general, 'Plan', bob(), {
    type: 'doc',
    content: [{ type: 'paragraph', content: [{ type: 'mention', attrs: { id: bob() } }] }],
  });
  renderChat(`/channels/${general}/documents/${document.id}`, [documentPage]);
  await userEvent.click(await screen.findByRole('textbox', { name: 'Text of Plan' }));
  await userEvent.click(screen.getByRole('button', { name: 'Comment on the selection' }));
  const dialog = await screen.findByRole('dialog', { name: 'Comment on the text' });
  expect(within(dialog).getByText('@Bob')).toBeInTheDocument();
  await userEvent.click(await within(dialog).findByRole('textbox', { name: 'Comment' }));
  await userEvent.paste('Sure?');
  await userEvent.click(within(dialog).getByRole('button', { name: 'Post comment' }));
  expect(
    await screen.findByRole('link', { name: 'Show in the document: @Bob' }),
  ).toBeInTheDocument();
});

test('a version shows beside the text and is restored', async () => {
  const { document, field } = await opened('');
  await act(() => mockCommitFrom(bob(), document.id, [typed(1, 'First words')]));
  await userEvent.click(screen.getByRole('button', { name: 'Versions' }));
  const pane = await screen.findByRole('region', { name: 'Versions' });
  const row = await within(pane).findByText('Changed by Bob');
  await act(() => mockCommitFrom(bob(), document.id, [typed(1, 'No ')]));
  await waitFor(() => {
    expect(field).toHaveTextContent('No First words');
  });
  await userEvent.click(within(pane).getByRole('button', { name: /:\d\d/ }));
  expect(row).not.toBeInTheDocument();
  const old = await screen.findByRole('article', { name: /^Text of/ });
  expect(old).toHaveTextContent(/^First words$/);
  await userEvent.click(screen.getByRole('button', { name: 'Restore this version' }));
  await waitFor(() => {
    expect(field).toHaveTextContent(/^First words$/);
  });
  expect(mockTextOf(document.id)).toBe('First words');
  // What was there before is among the versions.
  await waitFor(() => {
    expect(screen.getAllByText(/^Changed by/)).toHaveLength(3);
  });
});
