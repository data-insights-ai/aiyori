// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { http } from '../../mocks/http';
import { mockRealtime } from '../../mocks/realtime';
import { server } from '../../mocks/server';
import { state } from '../chat/mocks/chatState';
import { engineering, general, renderChat } from '../chat/testing';
import { mockDocument } from '../documents/mocks/documents';
import { documentPage, seenBlock } from '../documents/testing';
import { scrollToEnds } from '../../test/intersection';
import { mockAccounts } from '../identity/mocks/identity';
import { isQueryParams } from './queryParams';

test('a question in a document finds messages, and one deleted elsewhere leaves', async () => {
  const document = mockDocument(general, 'Plan', mockAccounts()[1]?.id ?? '');
  renderChat(`/channels/${general}/documents/${document.id}`, [documentPage]);
  await userEvent.click(await screen.findByRole('button', { name: 'Insert live data' }));
  await userEvent.click(await screen.findByRole('menuitem', { name: 'Answers from messages' }));
  const dialog = within(await screen.findByRole('dialog', { name: /answer a question/ }));
  await userEvent.type(dialog.getByRole('textbox', { name: 'Question' }), 'migration');
  await userEvent.click(dialog.getByRole('button', { name: 'Show' }));
  const block = await seenBlock('Answers from messages');
  const hits = await block.findAllByRole('listitem');
  expect(hits).toHaveLength(2);
  expect(hits[0]).toHaveTextContent('#engineering');

  const gone = state.messages.find(
    (m) => m.channelId === engineering && /migration/i.test(m.markdown),
  );
  if (!gone) throw new Error('no message');
  gone.deleted = true;
  await waitFor(() => {
    mockRealtime.emit(`channel:${engineering}`, {
      type: 'message.deleted',
      channelId: engineering,
      messageId: gone.id,
    });
    expect(block.getAllByRole('listitem')).toHaveLength(1);
  });
});

test('questions are asked one after the other, and one found by words alone says why', async () => {
  let open = 0;
  let most = 0;
  const asked: (string | null)[] = [];
  server.use(
    http.get('/search/workspace', async ({ query, response }) => {
      open += 1;
      most = Math.max(most, open);
      asked.push(query.get('q'));
      await new Promise((resolve) => setTimeout(resolve, 0));
      open -= 1;
      return response(200).json({
        items: [],
        channels: [],
        byMeaning: query.get('q') === 'first',
        ...(query.get('q') === 'first' ? {} : { problem: 'rateLimited' }),
      });
    }),
  );
  const ask = (q: string) => ({ type: 'liveBlock', attrs: { kind: 'query', params: { q } } });
  const document = mockDocument(general, 'Plan', mockAccounts()[1]?.id ?? '', {
    type: 'doc',
    content: [ask('first'), ask('second'), { type: 'paragraph' }],
  });
  renderChat(`/channels/${general}/documents/${document.id}`, [documentPage]);
  await screen.findAllByRole('region', { name: 'Answers from messages' });
  expect(asked).toEqual([]);
  scrollToEnds();
  expect(await screen.findByText(/^Found by words alone: too many searches/)).toBeInTheDocument();
  await waitFor(() => {
    expect(asked.toSorted()).toEqual(['first', 'second']);
  });
  expect(most).toBe(1);
});

test('a block takes a question and a number of messages alone', () => {
  expect(isQueryParams({ q: 'why', limit: 20 })).toBe(true);
  expect(isQueryParams({ q: 'why', limit: 21 })).toBe(false);
  expect(isQueryParams({ q: 'why', from: 'ada' })).toBe(false);
});
