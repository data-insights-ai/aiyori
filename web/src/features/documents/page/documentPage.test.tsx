// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type QueryClient, useQueryClient } from '@tanstack/react-query';
import { Outlet } from '@tanstack/react-router';
import { act, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { HttpResponse } from 'msw';

import { api } from '../../../api/client';
import { problemType } from '../../../api/problem';
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import { mockRealtime } from '../../../mocks/realtime';
import { server } from '../../../mocks/server';
import { meQuery } from '../../identity';
import { mockAccounts } from '../../identity/mocks/identity';
import { me, state as chat } from '../../chat/mocks/chatState';
import { groupToken } from '../../chat/markdown';
import { chatPages, general, renderChat } from '../../chat/testing';
import { mockGroups } from '../../groups/mocks/groups';
import { documentHandlers, mockCommitFrom, mockDocument, mockTextOf } from '../mocks/documents';
import { documentPage } from '../testing';

const bob = () => mockAccounts()[1]?.id ?? '';
const at = (id: string) => `/channels/${general}/documents/${id}`;

const paragraph = (text: string) => ({
  type: 'doc',
  content: [{ type: 'paragraph', ...(text !== '' && { content: [{ type: 'text', text }] }) }],
});
const insert = (pos: number, text: string) => ({
  stepType: 'replace',
  from: pos,
  to: pos,
  slice: { content: [{ type: 'text', text }] },
});

async function opened(title = 'Plan', text = 'First words') {
  const document = mockDocument(general, title, bob(), paragraph(text));
  const router = renderChat(at(document.id), [documentPage]);
  const field = await screen.findByRole('textbox', { name: `Text of ${title}` });
  return { document, field, router };
}

async function write(field: HTMLElement, text: string) {
  await userEvent.click(field);
  await userEvent.paste(text);
}

/** Has this device keep words written at the start of a document, unsent;
 * answers where. */
function keeps(id: string, words: string, confirmed: unknown = paragraph('First words')) {
  const key = `aiyori.document.${me()}.${id}`;
  const steps = [{ step: insert(1, words) }];
  localStorage.setItem(key, JSON.stringify({ version: 0, confirmed, steps }));
  return key;
}

/** Has the server no longer hold the commits a device needs to go on. */
function tooOld(id: string) {
  const behind = { type: problemType('document-behind'), title: 'Behind', status: 409 };
  const path = '/channel-documents/{documentId}/commits';
  server.use(
    http.get(path, ({ params, response }) =>
      params.documentId === id ? response('default').json(behind, { status: 409 }) : undefined,
    ),
    http.post(path, ({ params, response }) =>
      params.documentId === id ? response('default').json(behind, { status: 409 }) : undefined,
    ),
  );
}

test('what one writes is saved, and what others write shows where it belongs', async () => {
  const { document, field } = await opened();
  expect(field).toHaveTextContent('First words');
  await write(field, 'Mine. ');
  expect(await screen.findByText('Saved')).toBeInTheDocument();
  await waitFor(() => {
    expect(mockTextOf(document.id)).toContain('Mine.');
  });
  const end = (mockTextOf(document.id)?.length ?? 0) + 1;
  await act(() => mockCommitFrom(bob(), document.id, [insert(end, ' And Bob’s.')]));
  await waitFor(() => {
    expect(field).toHaveTextContent('And Bob’s.');
  });
  expect(field).toHaveTextContent('Mine.');
});

test('what came after the text was read, and what this device kept, shows at once', async () => {
  const document = mockDocument(general, 'Plan', bob(), paragraph('First words'));
  const read = await fetch(`/api/v1/channel-documents/${document.id}`);
  const early = (await read.json()) as { content: unknown };
  await mockCommitFrom(bob(), document.id, [insert(12, ' and Bob’s')]);
  server.use(
    http.get('/channel-documents/{documentId}', ({ response }) =>
      response.untyped(HttpResponse.json(early)),
    ),
  );
  keeps(document.id, 'Kept. ', early.content);
  renderChat(at(document.id), [documentPage]);
  const field = await screen.findByRole('textbox', { name: 'Text of Plan' });
  await waitFor(() => {
    expect(field).toHaveTextContent('Kept. First words and Bob’s');
  });
  await waitFor(() => {
    expect(mockTextOf(document.id)).toBe('Kept. First words and Bob’s');
  });
});

test('the page names who else is in the document', async () => {
  const { document } = await opened();
  act(() => {
    mockRealtime.emit(`channel:${general}`, {
      type: 'document.caret',
      channelId: general,
      documentId: document.id,
      userId: bob(),
      version: 0,
      anchor: 2,
      head: 2,
    });
  });
  expect(await screen.findByText('Also here: Bob')).toBeInTheDocument();
});

test('the tools format the text, and one tab stop leads to them', async () => {
  const { field } = await opened();
  await userEvent.click(field);
  const tools = within(screen.getByRole('toolbar', { name: 'Formatting' }));
  await userEvent.click(tools.getByRole('button', { name: 'Heading 2' }));
  expect(within(field).getByRole('heading', { level: 2 })).toHaveTextContent('First words');
  expect(tools.getByRole('button', { name: 'Heading 2' })).toHaveAttribute('aria-pressed', 'true');
  await userEvent.click(tools.getByRole('button', { name: 'Undo' }));
  expect(within(field).queryByRole('heading')).not.toBeInTheDocument();
  tools.getByRole('button', { name: 'Undo' }).focus();
  await userEvent.keyboard('{ArrowRight}');
  expect(tools.getByRole('button', { name: 'Redo' })).toHaveFocus();
  await userEvent.keyboard('{End}{ArrowLeft}{Enter}');
  await userEvent.click(await screen.findByRole('menuitem', { name: 'Insert a table' }));
  expect(within(field).getByRole('table')).toBeInTheDocument();
  await waitFor(() => {
    expect(field).toHaveFocus();
  });
  await userEvent.click(tools.getByRole('button', { name: 'Table' }));
  // The menu's own keys stay in it.
  await screen.findByRole('menuitem', { name: 'Delete the table' });
  await userEvent.keyboard('{End}{Home}');
  expect(screen.getByRole('menuitem', { name: 'Add a row below' })).toHaveFocus();
  await userEvent.click(await screen.findByRole('menuitem', { name: 'Delete the table' }));
  expect(within(field).queryByRole('table')).not.toBeInTheDocument();
});

test('@ offers the people of the conversation and mentions one', async () => {
  const { document, field } = await opened('Plan', '');
  await userEvent.click(field);
  await userEvent.paste('@Bo');
  const list = await screen.findByRole('listbox', { name: 'People to mention' });
  await userEvent.click(within(list).getByRole('option', { name: /Bob/ }));
  expect(field).toHaveTextContent('@Bob');
  // Stored by the account, so a new name shows everywhere.
  await waitFor(() => {
    expect(mockTextOf(document.id)).toBe(' ');
  });
});

test('a link gets its https, and an address that is none is said', async () => {
  const { document, field } = await opened('Plan', '');
  await userEvent.click(field);
  const tools = within(screen.getByRole('toolbar', { name: 'Formatting' }));
  await userEvent.click(tools.getByRole('button', { name: 'Link' }));
  await userEvent.keyboard('{Enter}');
  expect(within(field).queryByRole('link')).not.toBeInTheDocument();

  await userEvent.click(tools.getByRole('button', { name: 'Link' }));
  const address = await screen.findByRole('textbox', { name: 'Address' });
  await userEvent.clear(address);
  await userEvent.type(address, 'javascript:alert(1){Enter}');
  expect(address).toHaveAccessibleDescription(/Write a full address/);
  expect(within(field).queryByRole('link')).not.toBeInTheDocument();
  await userEvent.clear(address);
  await userEvent.type(address, 'example.org{Enter}');
  expect(within(field).getByRole('link')).toHaveAttribute('href', 'https://example.org');
  await waitFor(() => {
    expect(mockTextOf(document.id)).toContain('example.org');
  });
});

test('leaving with edits this device cannot keep asks first', async () => {
  const { field } = await opened();
  server.use(
    http.post('/channel-documents/{documentId}/commits', () => HttpResponse.error() as never),
  );
  const storage = vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
    throw new Error('blocked');
  });
  await write(field, 'Lost? ');
  await screen.findAllByText(/^Not saved yet/);
  await userEvent.click(screen.getByRole('link', { name: 'Back to #general' }));
  const dialog = await screen.findByRole('dialog', { name: 'Leave without saving?' });
  expect(field).toHaveTextContent('Lost?');
  await userEvent.click(within(dialog).getByRole('button', { name: 'Leave' }));
  await waitFor(() => {
    expect(field).not.toBeInTheDocument();
  });
  storage.mockRestore();
});

test('what one person wrote is neither sent nor kept once the next one is signed in', async () => {
  const document = mockDocument(general, 'Plan', bob(), paragraph('First words'));
  let answers = false;
  const sent = vi.fn();
  server.use(
    http.post('/channel-documents/{documentId}/commits', () => {
      if (answers) sent();
      return HttpResponse.error() as never;
    }),
  );
  let client: QueryClient | undefined;
  renderChat(at(document.id), [documentPage], function Layout() {
    client = useQueryClient();
    return <Outlet />;
  });
  const field = await screen.findByRole('textbox', { name: 'Text of Plan' });
  await write(field, 'For the board. ');
  await screen.findAllByText(/^Not saved yet/);
  const key = `aiyori.document.${me()}.${document.id}`;
  expect(localStorage.getItem(key)).toContain('For the board.');

  answers = true;
  act(() => {
    client?.setQueryData(meQuery.queryKey, (m) => m && { ...m, id: bob() });
    localStorage.removeItem(key);
  });
  await waitFor(() => {
    expect(field).not.toBeInTheDocument();
  });
  // The next person's page is open, so the first one's ended.
  await screen.findByRole('textbox', { name: 'Text of Plan' });
  expect(sent).not.toHaveBeenCalled();
  expect(Object.keys(localStorage).filter((k) => k.startsWith('aiyori.document.'))).toEqual([]);
});

test('a group is mentioned by its handle', async () => {
  const text = paragraph('');
  Object.assign(text.content[0] ?? {}, {
    content: [{ type: 'mention', attrs: { id: groupToken(mockGroups()[0]?.id ?? '') } }],
  });
  const document = mockDocument(general, 'Plan', bob(), text);
  renderChat(at(document.id), [documentPage]);
  expect(await screen.findByText('@backend')).toBeInTheDocument();
});

test('edits kept on the device stay there while their writer may only read, and are said', async () => {
  const channel = chat.channels.find((c) => c.id === general);
  if (channel) channel.archived = true;
  const document = mockDocument(general, 'Plan', bob(), paragraph('First words'));
  const key = keeps(document.id, 'Kept. ');
  renderChat(at(document.id), [documentPage]);
  expect(await screen.findByRole('alert')).toHaveTextContent('were not accepted');
  expect(screen.getByRole('textbox', { name: 'Text of Plan' })).toHaveTextContent('Kept. First');
  expect(localStorage.getItem(key)).toContain('Kept.');
});

test('what another release kept is left alone, and the document opens', async () => {
  const document = mockDocument(general, 'Plan', bob(), paragraph('First words'));
  const key = `aiyori.document.${me()}.${document.id}`;
  const later = JSON.stringify({
    version: 0,
    confirmed: { type: 'doc', content: [{ type: 'later' }] },
    steps: [],
  });
  localStorage.setItem(key, later);
  renderChat(at(document.id), [documentPage]);
  const field = await screen.findByRole('textbox', { name: 'Text of Plan' });
  await write(field, 'More. ');
  await waitFor(() => {
    expect(mockTextOf(document.id)).toContain('More.');
  });
  expect(localStorage.getItem(key)).toBe(later);
});

test('nothing stays on the device of a document one may not read any more', async () => {
  const id = '0193a5d0-0000-7000-9000-0000000000ff';
  localStorage.setItem(`aiyori.document.${me()}.${id}`, '{}');
  renderChat(at(id), [documentPage]);
  await screen.findByText('Document not found');
  await waitFor(() => {
    expect(localStorage.getItem(`aiyori.document.${me()}.${id}`)).toBeNull();
  });
});

test('whoever may not post only reads, and deletes what they may', async () => {
  const channel = chat.channels.find((c) => c.id === general);
  if (channel) channel.archived = true;
  const { field } = await opened();
  expect(field).toHaveAttribute('contenteditable', 'false');
  expect(field).toHaveAttribute('aria-readonly', 'true');
  expect(screen.queryByRole('toolbar', { name: 'Formatting' })).not.toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Document actions' }));
  expect(await screen.findByRole('menuitem', { name: 'Delete document' })).toBeInTheDocument();
  expect(screen.queryByRole('menuitem', { name: 'Rename' })).not.toBeInTheDocument();
});

test('an edit the server refuses is said, with a way back to the saved text', async () => {
  const { document, field } = await opened();
  server.use(
    http.post('/channel-documents/{documentId}/commits', ({ response }) =>
      response('default').json(problem(422), { status: 422 }),
    ),
  );
  await write(field, 'Refused. ');
  expect(await screen.findByRole('alert')).toHaveTextContent('were not accepted');
  expect(field).toHaveAttribute('contenteditable', 'false');
  expect(screen.queryByRole('toolbar', { name: 'Formatting' })).not.toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Copy the text' })).toBeInTheDocument();
  server.use(...documentHandlers);
  await userEvent.click(screen.getByRole('button', { name: 'Load the saved document' }));
  await waitFor(() => {
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  });
  const again = await screen.findByRole('textbox', { name: 'Text of Plan' });
  expect(again).toHaveTextContent('First words');
  expect(again).not.toHaveTextContent('Refused');
  expect(mockTextOf(document.id)).toBe('First words');
});

test('a device away longer than commits are kept brings its text as a new document', async () => {
  const document = mockDocument(general, 'Plan', bob(), paragraph('First words'));
  const key = keeps(document.id, 'Mine. ');
  await mockCommitFrom(bob(), document.id, [insert(1, 'Later. ')]);
  tooOld(document.id);
  const router = renderChat(at(document.id), [documentPage]);
  // The first try finds no room, and the second makes no second document.
  const full = vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
    throw new Error('full');
  });
  const save = await screen.findByRole('button', { name: 'Save as a new document' });
  await userEvent.click(save);
  expect(await screen.findByText(/no room for the text/)).toBeInTheDocument();
  expect(localStorage.getItem(key)).not.toBeNull();
  full.mockRestore();
  const create = vi.fn();
  server.use(
    http.post('/channels/{channelId}/documents', () => {
      create();
      return undefined;
    }),
  );
  await userEvent.click(save);
  const title = 'Plan (my version)';
  const field = await screen.findByRole('textbox', { name: `Text of ${title}` });
  expect(field).toHaveTextContent('Mine. First words');
  const id = router.state.location.pathname.split('/').at(-1) ?? '';
  expect(id).not.toBe(document.id);
  expect(create).not.toHaveBeenCalled();
  await waitFor(() => {
    expect(mockTextOf(id)).toBe('Mine. First words');
  });
  expect(mockTextOf(document.id)).toBe('Later. First words');
  expect(localStorage.getItem(key)).toBeNull();
});

test('a new document names whom the text mentions, never before the names are read', async () => {
  const mention = (id: string) => ({ type: 'mention', attrs: { id } });
  const away = {
    id: mockAccounts()[2]?.id ?? '',
    displayName: mockAccounts()[2]?.displayName ?? '',
  };
  await api.POST('/users/{userId}/disable', { params: { path: { userId: away.id } } });
  const nobody = '0193a5d0-0000-7000-8000-ffffffffffff';
  const text = {
    type: 'doc',
    content: [{ type: 'paragraph', content: [mention(bob()), mention(away.id), mention(nobody)] }],
  };
  const document = mockDocument(general, 'Plan', bob(), text);
  keeps(document.id, 'Ask ', text);
  tooOld(document.id);
  const create = vi.fn();
  let down = true;
  server.use(
    http.get('/directory/entries', ({ response }) =>
      down ? response('default').json(problem(500), { status: 500 }) : undefined,
    ),
    http.post('/channels/{channelId}/documents', () => {
      create();
      return undefined;
    }),
  );
  const router = renderChat(at(document.id), [documentPage]);
  const save = await screen.findByRole('button', { name: 'Save as a new document' });
  await userEvent.click(save);
  expect(await screen.findByText(/names mentioned in the text could not be read/)).toBeVisible();
  expect(create).not.toHaveBeenCalled();
  down = false;
  await userEvent.click(save);
  await screen.findByRole('textbox', { name: 'Text of Plan (my version)' });
  const id = router.state.location.pathname.split('/').at(-1) ?? '';
  const bobs = mockAccounts()[1]?.displayName ?? '';
  await waitFor(() => {
    expect(mockTextOf(id)).toContain(`Ask @${bobs}@${away.displayName}`);
  });
  expect(mockTextOf(id)).not.toContain('Someone');
});

test('a document the workspace has to keep is not deleted, and says why', async () => {
  const mine = mockDocument(general, 'Draft');
  server.use(
    http.delete('/channel-documents/{documentId}', ({ response }) =>
      response('default').json(problem(409), { status: 409 }),
    ),
  );
  renderChat(at(mine.id), [documentPage]);
  await userEvent.click(await screen.findByRole('button', { name: 'Document actions' }));
  await userEvent.click(await screen.findByRole('menuitem', { name: 'Delete document' }));
  const ask = within(await screen.findByRole('dialog', { name: 'Delete “Draft”?' }));
  await userEvent.click(ask.getByRole('button', { name: 'Delete document' }));
  expect(await ask.findByText(/has to be kept for now/)).toBeInTheDocument();
  expect(mockTextOf(mine.id)).toBe('');
});

test('a document is renamed and deleted from its menu', async () => {
  const mine = mockDocument(general, 'Draft');
  const router = renderChat(at(mine.id), [...chatPages, documentPage]);
  await screen.findByRole('textbox', { name: 'Text of Draft' });
  await userEvent.click(screen.getByRole('button', { name: 'Document actions' }));
  await userEvent.click(await screen.findByRole('menuitem', { name: 'Rename' }));
  const dialog = within(await screen.findByRole('dialog', { name: 'Rename' }));
  await userEvent.clear(dialog.getByRole('textbox', { name: 'Title' }));
  await userEvent.type(dialog.getByRole('textbox', { name: 'Title' }), 'Final');
  await userEvent.click(dialog.getByRole('button', { name: 'Save' }));
  expect(await screen.findByRole('textbox', { name: 'Text of Final' })).toBeInTheDocument();
  expect(await screen.findByRole('heading', { level: 1, name: 'Final' })).toBeInTheDocument();

  await userEvent.click(screen.getByRole('button', { name: 'Document actions' }));
  await userEvent.click(await screen.findByRole('menuitem', { name: 'Delete document' }));
  const ask = within(await screen.findByRole('dialog', { name: 'Delete “Final”?' }));
  await userEvent.click(ask.getByRole('button', { name: 'Delete document' }));
  await waitFor(() => {
    expect(router.state.location.pathname).toBe(`/channels/${general}`);
  });
  expect(mockTextOf(mine.id)).toBeUndefined();
});

test('a document that is not there says so', async () => {
  renderChat(at('0193a5d0-0000-7000-9000-0000000000ff'), [documentPage]);
  expect(await screen.findByText('Document not found')).toBeInTheDocument();
});
