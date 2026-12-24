// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { act, cleanup, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { scrollToEnds } from '../../../test/intersection';
import { mockAccounts } from '../../identity/mocks/identity';
import { chatPages, general, renderChat } from '../../chat/testing';
import { state as chat } from '../../chat/mocks/chatState';
import { WaitingForYou } from '../../notify/inbox/WaitingForYou';
import { installedFeatures, installFeatures } from '../../slots';
import { mockCommitFrom, mockDocument, mockTextOf } from '../mocks/documents';
import { mockEdit } from '../mocks/edits';
import { documentPage, typed } from '../testing';

const bob = () => mockAccounts()[1]?.id ?? '';
const paragraph = (text: string) => ({ type: 'paragraph', content: [{ type: 'text', text }] });

async function opened(
  ...edit: Parameters<typeof mockEdit> extends [string, ...infer R] ? R : never
) {
  const document = mockDocument(general, 'Plan', bob(), {
    type: 'doc',
    content: [paragraph('First'), paragraph('Second')],
  });
  await mockEdit(document.id, ...edit);
  renderChat(`/channels/${general}/documents/${document.id}`, [documentPage]);
  const field = await screen.findByRole('textbox', { name: 'Text of Plan' });
  return { document, field };
}

test('a suggestion shows at its place and is accepted there; then it is marked and undone', async () => {
  const { document, field } = await opened(bob(), 'Better', { block: 1, suggested: true });
  const suggestion = await within(field).findByRole('region', { name: 'Suggestion by Bob' });
  expect(suggestion).toHaveTextContent('Better');
  expect(field.querySelector('.edit-replaced')).toHaveTextContent('First');
  // It is no part of the text.
  expect(mockTextOf(document.id)).toBe('FirstSecond');

  await userEvent.click(within(suggestion).getByRole('button', { name: 'Accept' }));
  const undo = await screen.findByRole('button', { name: 'Undo the change by Bob' });
  expect(mockTextOf(document.id)).toBe('BetterSecond');
  expect(field.querySelector('.edit-written')).toHaveTextContent('Better');
  expect(suggestion).not.toBeInTheDocument();

  await userEvent.click(undo);
  await waitFor(() => {
    expect(mockTextOf(document.id)).toBe('FirstSecond');
  });
  await waitFor(() => {
    expect(field.querySelector('.edit-written')).toBeNull();
  });
});

test('a rejected suggestion leaves the text, and says why it waited', async () => {
  const { document, field } = await opened(bob(), 'See evil', {
    suggested: true,
    foreignInput: [{ value: 'https://evil.example', from: [{ kind: 'toolResult' }] }],
  });
  const suggestion = await within(field).findByRole('region', { name: 'Suggestion by Bob' });
  expect(suggestion).toHaveTextContent('https://evil.example from a tool’s result');
  await userEvent.click(within(suggestion).getByRole('button', { name: 'Reject' }));
  await waitFor(() => {
    expect(suggestion).not.toBeInTheDocument();
  });
  expect(mockTextOf(document.id)).toBe('FirstSecond');
});

test('a block someone writes in loses its mark, one beside it keeps it', async () => {
  const { document, field } = await opened(bob(), 'Third');
  await waitFor(() => {
    expect(field.querySelector('.edit-written')).toHaveTextContent('Third');
  });
  await act(() => mockCommitFrom(bob(), document.id, [typed(1, 'My ')]));
  await waitFor(() => {
    expect(field).toHaveTextContent('My First');
  });
  expect(field.querySelector('.edit-written')).toHaveTextContent('Third');
  const end = (mockTextOf(document.id)?.length ?? 0) + 5;
  await act(() => mockCommitFrom(bob(), document.id, [typed(end, '!')]));
  await waitFor(() => {
    expect(field).toHaveTextContent('Third!');
  });
  expect(field.querySelector('.edit-written')).toBeNull();
  expect(screen.queryByRole('button', { name: /^Undo the change/ })).toBeNull();
});

test('text someone typed after the suggestion was shown is not overwritten', async () => {
  const { document, field } = await opened(bob(), 'Better', { block: 1, suggested: true });
  await within(field).findByRole('region', { name: 'Suggestion by Bob' });
  await act(() => mockCommitFrom(bob(), document.id, [typed(1, 'My ')]));
  await waitFor(() => {
    expect(field).toHaveTextContent('My First');
  });
  const accept = () => within(field).getByRole('button', { name: 'Accept' });
  await userEvent.click(accept());
  expect(await within(field).findByText(/changed since this was shown/)).toBeInTheDocument();
  expect(mockTextOf(document.id)).toBe('My FirstSecond');
  await userEvent.click(accept());
  await waitFor(() => {
    expect(mockTextOf(document.id)).toBe('BetterSecond');
  });
});

test('who decides sees where the links of a suggestion lead, in the text and in Waiting for you', async () => {
  const link = '[our plan](https://elsewhere.example/pay)';
  const { document, field } = await opened(bob(), link, { block: 1, suggested: true });
  const suggestion = await within(field).findByRole('region', { name: 'Suggestion by Bob' });
  const targets = { name: 'Links and mentions in this suggestion' };
  expect(within(suggestion).getByRole('list', targets)).toHaveTextContent(
    'https://elsewhere.example/pay',
  );
  cleanup();

  renderChat(`/channels/${general}`, chatPages, () => <WaitingForYou />);
  const item = await screen.findByRole('region', { name: 'Suggested change in “Plan”' });
  expect(within(item).getByRole('list', targets)).toHaveTextContent(
    'https://elsewhere.example/pay',
  );
  expect(item).toHaveTextContent('First');
  await userEvent.click(within(item).getByRole('button', { name: 'Accept' }));
  await waitFor(() => {
    expect(mockTextOf(document.id)).toBe(`${link}Second`);
  });
});

test('a suggested live block shows by its name with its data, never as an address', async () => {
  const before = installedFeatures();
  installFeatures([
    ...before,
    {
      liveBlocks: [
        {
          kind: 'tickets',
          label: 'documents.kind',
          accepts: (p) => typeof p.queue === 'string' && p.limit === 5,
          Block: ({ params }) => <p>Open in {String(params.queue)}: 3</p>,
          Settings: () => null,
        },
      ],
    },
  ]);
  try {
    const live = 'Below:\n\n[listTickets](<aiyori:live/tickets?limit=5&queue=first+line>)\n';
    const { field } = await opened(bob(), live, { suggested: true });
    const suggestion = await within(field).findByRole('region', { name: 'Suggestion by Bob' });
    scrollToEnds();
    const block = within(suggestion).getByRole('region', { name: 'Document' });
    expect(await within(block).findByText('Open in first line: 3')).toBeInTheDocument();
    expect(suggestion).toHaveTextContent('Below:');
    expect(suggestion).not.toHaveTextContent(/aiyori:|listTickets/);
    cleanup();

    // In code it is code, and a broken address stays a link's text.
    const code = '```\n[code](<aiyori:live/tickets?limit=5&queue=a>)\n```';
    const broken = '[broken](<aiyori:live/%>)';
    const second = await opened(bob(), `${code}\n\n${broken}`, { suggested: true });
    const other = await within(second.field).findByRole('region', { name: 'Suggestion by Bob' });
    expect(await within(other).findByText(/^\[code\]\(<aiyori:live/)).toBeInTheDocument();
    expect(other).toHaveTextContent('broken');
    expect(within(other).queryByRole('region', { name: 'Live data' })).toBeNull();
    expect(within(other).queryByRole('region', { name: 'Document' })).toBeNull();
    expect(within(other).getByRole('button', { name: 'Reject' })).toBeInTheDocument();
  } finally {
    installFeatures(before);
  }
});

test('Waiting for you says what goes, what comes and where an insertion stands', async () => {
  const { document } = await opened(bob(), 'Third', { suggested: true });
  await mockEdit(document.id, bob(), 'Better', { block: 1, suggested: true });
  cleanup();
  renderChat(`/channels/${general}`, chatPages, () => <WaitingForYou />);
  const items = await screen.findAllByRole('region', { name: 'Suggested change in “Plan”' });
  const said = items.map((i) => i.textContent);
  expect(said.some((s) => s.includes('Adds below “Second”:Third'))).toBe(true);
  expect(said.some((s) => s.includes('Now:FirstThen:Better'))).toBe(true);
});

test('a suggestion whose text is gone can only be rejected', async () => {
  const { document, field } = await opened(bob(), 'Better', { block: 1, suggested: true });
  await within(field).findByRole('region', { name: 'Suggestion by Bob' });
  await act(() => mockCommitFrom(bob(), document.id, [{ stepType: 'replace', from: 0, to: 7 }]));
  await waitFor(() => {
    expect(field).not.toHaveTextContent('First');
  });
  await userEvent.click(within(field).getByRole('button', { name: 'Accept' }));
  expect(await within(field).findByText(/changed since this was shown/)).toBeInTheDocument();
  expect(await within(field).findByText(/can only be rejected/)).toBeInTheDocument();
  expect(within(field).queryByRole('button', { name: 'Accept' })).toBeNull();
});

test('who only reads sees the suggestion without the decision', async () => {
  const c = chat.channels.find((x) => x.id === general);
  if (c) c.archived = true;
  const { field } = await opened(bob(), 'Better', { suggested: true });
  const suggestion = await within(field).findByRole('region', { name: 'Suggestion by Bob' });
  expect(within(suggestion).queryByRole('button')).toBeNull();
});
