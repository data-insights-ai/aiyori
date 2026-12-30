// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { fireEvent, screen, within } from '@testing-library/react';

import { chatPages, general, releaseThread, renderChat } from '../chat/testing';

const plan = { dataTransfer: { types: ['Files'], files: [new File(['x'], 'plan.txt')] } };
const hint = 'Drop the files to attach them.';

/** The channel and its open thread, each with its writing field. */
async function opened() {
  renderChat(`/channels/${general}?thread=${releaseThread}`, chatPages);
  const thread = await screen.findByRole('region', { name: 'Thread' });
  await within(thread).findByRole('button', { name: 'Add' });
  const channel = screen.getByRole('region', { name: '#general' });
  await within(channel).findByRole('button', { name: 'Add' });
  return { thread, channel };
}

const files = 'Files for this message';

test('a file dropped on the messages is attached there, in the channel or in the thread', async () => {
  const { thread, channel } = await opened();
  const message = within(channel).getAllByRole('article')[0] ?? channel;
  fireEvent.dragOver(message, plan);
  expect(within(channel).getByText(hint)).toBeInTheDocument();
  expect(within(thread).queryByText(hint)).not.toBeInTheDocument();
  fireEvent.drop(message, plan);
  const attached = await within(channel).findByRole('list', { name: files });
  expect(within(attached).getByText('plan.txt')).toBeInTheDocument();
  expect(within(thread).queryByRole('list', { name: files })).not.toBeInTheDocument();
  expect(screen.queryByText(hint)).not.toBeInTheDocument();

  fireEvent.drop(within(thread).getAllByRole('article')[0] ?? thread, plan);
  expect(await within(thread).findByRole('list', { name: files })).toBeInTheDocument();
});

test('dragging away shows no more frame', async () => {
  const { channel } = await opened();
  fireEvent.dragOver(channel, plan);
  fireEvent.dragLeave(channel, { ...plan, relatedTarget: document.body });
  expect(screen.queryByText(hint)).not.toBeInTheDocument();
});

test('a picture dragged from the page is not attached, and a file after it is', async () => {
  const { channel } = await opened();
  fireEvent.dragStart(within(channel).getAllByRole('article')[0] ?? channel, plan);
  fireEvent.dragOver(channel, plan);
  fireEvent.drop(channel, plan);
  expect(screen.queryByText(hint)).not.toBeInTheDocument();
  expect(within(channel).queryByRole('list', { name: files })).not.toBeInTheDocument();
  // Its element may be gone before the drag ends: no dragend follows.
  fireEvent.pointerMove(document.body);
  fireEvent.drop(channel, plan);
  expect(await within(channel).findByRole('list', { name: files })).toBeInTheDocument();
});

test('pasted files are attached; copied text with a picture of itself is not', async () => {
  const { channel } = await opened();
  const field = await within(channel).findByRole('textbox');
  const { files: pasted } = plan.dataTransfer;
  const getData = () => '';
  fireEvent.paste(field, {
    clipboardData: { types: ['text/plain', 'text/html', 'Files'], files: pasted, getData },
  });
  expect(within(channel).queryByRole('list', { name: files })).not.toBeInTheDocument();
  // A file copied in the Finder brings its name.
  fireEvent.paste(field, {
    clipboardData: { types: ['text/plain', 'Files'], files: pasted, getData },
  });
  expect(await within(channel).findByRole('list', { name: files })).toBeInTheDocument();
});
