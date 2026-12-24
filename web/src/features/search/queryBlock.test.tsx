// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { mockRealtime } from '../../mocks/realtime';
import { state } from '../chat/mocks/chatState';
import { engineering, general, renderChat } from '../chat/testing';
import { mockDocument } from '../documents/mocks/documents';
import { documentPage } from '../documents/testing';
import { mockAccounts } from '../identity/mocks/identity';

test('a question in a document finds messages, and one deleted elsewhere leaves', async () => {
  const document = mockDocument(general, 'Plan', mockAccounts()[1]?.id ?? '');
  renderChat(`/channels/${general}/documents/${document.id}`, [documentPage]);
  await userEvent.click(await screen.findByRole('button', { name: 'Insert live data' }));
  await userEvent.click(await screen.findByRole('menuitem', { name: 'Answers from messages' }));
  const dialog = within(await screen.findByRole('dialog', { name: /answer a question/ }));
  await userEvent.type(dialog.getByRole('textbox', { name: 'Question' }), 'migration');
  await userEvent.click(dialog.getByRole('button', { name: 'Show' }));
  const block = within(await screen.findByRole('region', { name: 'Answers from messages' }));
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
