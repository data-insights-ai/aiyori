// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Documents of #general, made end-to-end encrypted, on the mock server:
// Ada's and Bob's devices write one together that the server cannot read,
// members choose where their texts differ, and comments stand on their
// words.
import { cleanup, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { http as mswHttp, HttpResponse } from 'msw';

import { api } from '../../../api/client';
import { ProblemError, problemType } from '../../../api/problem';
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import { server } from '../../../mocks/server';
import { state } from '../../chat/mocks/chatState';
import {
  chatPages,
  engineering,
  general,
  openAdd,
  renderChat,
  renderPage,
} from '../../chat/testing';
import { engineOf } from '../../encryption/engineClient';
import { ada, bob, bothIn, encrypts } from '../../encryption/testing';
import { post } from '../../encryption/sealing';
import { mockSignInAs } from '../../identity/mocks/identity';
import { preloadSlots } from '../../slots';
import { forgetGoneDocument, GoneWatch } from '../encrypted';
import { openDocumentOf } from '../encrypted/openDocument';
import { serverOf } from '../encrypted/server';
import { documentOf, mockDocument } from '../mocks/documents';
import { mockSealed } from '../mocks/sealed';
import { documentSchema } from '../schema';
import { schemaNumber } from '../schemaNumber';
import { writeText } from '../sealed';
import { documentPage, seenBlock } from '../testing';

beforeAll(preloadSlots);
encrypts(general);
beforeEach(() => bothIn(general));

const pages = [...chatPages, documentPage];

/** The app at a path on the device of who. */
function appOn(who: string, path: string) {
  cleanup();
  const router = renderChat(path, pages);
  // After the render, before its first request answers: the page is who's.
  mockSignInAs(who);
  return router;
}

const at = (id: string) => `/channels/${general}/documents/${id}`;
const textOf = (title: string) => screen.findByRole('textbox', { name: `Text of ${title}` });

/** Creates a document as Ada from the composer; it answers its id. */
async function created(title: string) {
  const router = appOn(ada, `/channels/${general}`);
  await userEvent.click((await openAdd()).getByRole('button', { name: 'Document…' }));
  const dialog = within(await screen.findByRole('dialog', { name: 'New document' }));
  await userEvent.type(dialog.getByRole('textbox', { name: 'Title' }), title);
  await userEvent.click(dialog.getByRole('button', { name: 'Create' }));
  const field = await textOf(title);
  return { id: router.state.location.pathname.split('/').at(-1) ?? '', field };
}

async function write(field: HTMLElement, text: string) {
  await userEvent.click(field);
  await userEvent.paste(text);
}

/** Waits until the server keeps so many entries. */
const stored = (id: string, count: number) =>
  waitFor(() => {
    expect(mockSealed(id).entries).toHaveLength(count);
  });

/** Ada's document with a line of text, and where it is. */
async function offsite() {
  const { id, field } = await created('Offsite');
  await write(field, 'By the lake.');
  await stored(id, 2);
  const of = { id, channelId: general, messageId: state.messages.at(-1)?.id ?? '' };
  return { id, field, of };
}

test('two devices write a document the server cannot read', async () => {
  const { id, field } = await created('Offsite');
  await write(field, 'By the lake.');
  await stored(id, 2);
  expect(JSON.stringify(mockSealed(id))).not.toMatch(/Offsite|lake/);
  expect(JSON.stringify(state.messages)).not.toContain('Offsite');

  appOn(bob, at(id));
  const his = await textOf('Offsite');
  expect(his).toHaveTextContent('By the lake.');
  await write(his, 'In May. ');
  await stored(id, 3);

  // Her message's card names it, and leads to what both wrote.
  appOn(ada, `/channels/${general}`);
  await userEvent.click(await screen.findByRole('link', { name: 'Open Offsite' }));
  await waitFor(async () => {
    expect(await textOf('Offsite')).toHaveTextContent('In May. By the lake.');
  });
});

test('where texts differ nobody writes until a member chose one', async () => {
  const { id, field } = await created('Offsite');
  await write(field, 'By the lake.');
  await stored(id, 2);
  // Bob's device stores a text nobody else has.
  mockSignInAs(bob);
  const of = { id, channelId: general, messageId: state.messages.at(-1)?.id ?? '' };
  const his = openDocumentOf(engineOf(bob), of);
  await his.start();
  const { version, hash: previous } = his.state().shown.stood?.held ?? { version: 0, hash: '' };
  const paragraph = documentSchema.node('paragraph', null, [documentSchema.text('In the hills.')]);
  const params = { dataSetId: crypto.randomUUID(), as: 'table' };
  const data = documentSchema.node('liveBlock', { kind: 'data', params });
  const doc = documentSchema.node('doc', null, [paragraph, data]);
  const ref = crypto.randomUUID();
  const entry = { kind: 'snapshot' as const, version, ref, schema: schemaNumber };
  const head = { ...entry, documentId: id, previous, others: [] };
  const plain = writeText({ title: 'Offsite', doc });
  const { sealed, at: place } = await engineOf(bob).sealEntry(general, head, plain);
  await serverOf(id).send({ ...entry, sealed, epoch: place.e });

  appOn(ada, at(id));
  const list = within(await screen.findByRole('list', { name: 'Texts to choose from' }));
  const keep = { name: 'Keep this device’s text as a new document' };
  expect(await screen.findByRole('button', keep)).toBeInTheDocument();
  expect(await textOf('Offsite')).toHaveAttribute('contenteditable', 'false');
  await userEvent.click(list.getByRole('button', { name: /^Read: Bob’s text/ }));
  const read = within(await screen.findByRole('dialog', { name: 'Offsite' }));
  expect(read.getByText('In the hills.')).toBeInTheDocument();
  // The server reads nothing there, so no live data comes from it.
  const block = within(read.getByRole('region', { name: 'Data set' }));
  expect(
    block.getByText('Not available in an end-to-end encrypted conversation.'),
  ).toBeInTheDocument();
  await userEvent.click(read.getByRole('button', { name: 'Close' }));
  await userEvent.click(list.getByRole('button', { name: 'Use this text: Your text' }));
  await waitFor(async () => {
    expect(await textOf('Offsite')).toHaveAttribute('contenteditable', 'true');
  });
  expect(screen.queryByRole('list', { name: 'Texts to choose from' })).not.toBeInTheDocument();
  expect(await textOf('Offsite')).toHaveTextContent('By the lake.');
});

test('while its editor is open, the text on screen is known with the edits not sent yet', async () => {
  const { field, of } = await offsite();
  const hers = openDocumentOf(engineOf(ada), of);
  vi.spyOn(hers.text.wire, 'send').mockReturnValue(new Promise(() => undefined));
  await write(field, 'In May. ');
  expect(hers.state().shown.stood?.held.text.doc.textContent).toBe('By the lake.');
  expect(hers.onScreen?.().textContent).toContain('In May.');
  cleanup();
  expect(hers.onScreen).toBeUndefined();
});

test('a device whose store does not give the edits it kept says so', async () => {
  const { id } = await created('Offsite');
  vi.spyOn(engineOf(ada), 'documentDraft').mockRejectedValue(new Error('no store'));
  appOn(ada, at(id));
  expect(await screen.findByRole('alert')).toBeInTheDocument();
  expect(screen.queryByRole('textbox', { name: /^Text of/ })).not.toBeInTheDocument();
});

test('a comment is sealed with its words, and its reply leads to them', async () => {
  const { id, field } = await created('Offsite');
  await write(field, 'By the lake.');
  await stored(id, 2);
  await screen.findByText('Saved');
  await userEvent.click(screen.getByRole('button', { name: 'Comment on the selection' }));
  const dialog = within(await screen.findByRole('dialog', { name: 'Comment on the text' }));
  await userEvent.type(dialog.getByRole('textbox', { name: 'Comment' }), 'Which one?');
  await userEvent.click(dialog.getByRole('button', { name: 'Post comment' }));
  expect(
    await screen.findByRole('link', { name: 'Show in the document: By the lake.' }),
  ).toBeInTheDocument();
  expect(field.querySelector('[data-comment]')).toHaveTextContent('By the lake.');
  expect(JSON.stringify(state.messages)).not.toMatch(/Which one|lake/);
});

test('an earlier version is restored, and the text it replaces stays among them', async () => {
  const { id, field } = await created('Offsite');
  await write(field, 'By the lake.');
  await stored(id, 2);
  await userEvent.click(screen.getByRole('button', { name: 'Versions' }));
  const pane = within(await screen.findByRole('region', { name: 'Versions' }));
  await userEvent.click(await pane.findByRole('button', { name: /\d/ }));
  await userEvent.click(await screen.findByRole('button', { name: 'Restore this version' }));
  await waitFor(() => {
    expect(field).not.toHaveTextContent('lake');
  });
  const kinds = mockSealed(id).entries.map((e) => e.kind);
  expect(kinds).toEqual(['snapshot', 'commit', 'snapshot', 'commit']);
});

test('it asks for no edits of automation, neither in the text nor beside the versions', async () => {
  const asked: string[] = [];
  const hear = ({ request }: { request: Request }) => {
    asked.push(new URL(request.url).pathname);
  };
  server.events.on('request:start', hear);
  try {
    const { id } = await created('Offsite');
    await userEvent.click(screen.getByRole('button', { name: 'Versions' }));
    const pane = within(await screen.findByRole('region', { name: 'Versions' }));
    await pane.findByRole('button', { name: /\d/ });
    expect(asked.some((path) => path.includes(id))).toBe(true);
    expect(asked.filter((path) => path.endsWith('/edits'))).toEqual([]);
  } finally {
    server.events.removeListener('request:start', hear);
  }
});

test('text that can no longer be sent is copied, not saved as a new document', async () => {
  const { id } = await created('Offsite');
  // From her next words on, what came before them is no longer kept.
  const of = { id, channelId: general, messageId: state.messages.at(-1)?.id ?? '' };
  const { wire } = openDocumentOf(engineOf(ada), of).text;
  const behind = new ProblemError(409, 'Behind', undefined, problemType('document-behind'));
  const { after } = wire;
  let late = false;
  vi.spyOn(wire, 'after').mockImplementation((v) => (late ? Promise.reject(behind) : after(v)));
  vi.spyOn(wire, 'send').mockImplementation(() => {
    late = true;
    return Promise.reject(behind);
  });
  appOn(ada, at(id));
  await write(await textOf('Offsite'), 'By the lake.');
  expect(await screen.findByRole('button', { name: 'Copy the text' })).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Save as a new document' })).not.toBeInTheDocument();
});

test('a document the server claims to read is not opened in an encrypted conversation', async () => {
  const plain = mockDocument(general, 'Read by the server');
  appOn(ada, at(plain.id));
  expect(await screen.findByText('Document not opened')).toBeInTheDocument();
  expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
  appOn(ada, `/channels/${general}`);
  await screen.findByRole('feed', { name: 'Messages' });
  expect(screen.queryByText('Read by the server')).not.toBeInTheDocument();
});

test('a document that comes back after it was deleted opens only on the person’s word', async () => {
  const { id, of } = await offsite();
  openDocumentOf(engineOf(ada), of).forget();
  appOn(ada, at(id));
  expect(await screen.findByText(/lists it again/)).toBeInTheDocument();
  expect(screen.queryByRole('textbox', { name: /^Text of/ })).not.toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Start from the stored text' }));
  const asked = within(await screen.findByRole('dialog', { name: 'Start from the stored text?' }));
  await userEvent.click(asked.getByRole('button', { name: 'Start from the stored text' }));
  expect(await textOf('Offsite')).toHaveTextContent('By the lake.');
});

test('a document opens only in its own conversation, and never in clear once it was sealed', async () => {
  const { id } = await created('Offsite');
  const other = state.channels.find((c) => !c.encrypted && c.id !== general)?.id ?? '';
  appOn(ada, `/channels/${other}/documents/${id}`);
  expect(await screen.findByText('Document not found')).toBeInTheDocument();
  // The server moves it to a conversation it can read.
  const kept = documentOf(id);
  if (!kept) throw new Error('no document');
  kept.document = { ...kept.document, channelId: other, title: 'Offsite' };
  delete kept.document.sealed;
  appOn(ada, `/channels/${other}/documents/${id}`);
  expect(await screen.findByText('Document not opened')).toBeInTheDocument();
  expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
});

test('of live blocks it takes a poll of its own conversation, tallied on the device', async () => {
  const poll = { options: ['May', 'June'] };
  const own = await post(general, { markdown: 'When?', poll });
  const other = await api.POST('/channels/{channelId}/messages', {
    params: { path: { channelId: engineering } },
    body: { markdown: 'Where?', poll },
  });
  await created('Offsite');
  await userEvent.click(await screen.findByRole('button', { name: 'Insert live data' }));
  expect(screen.getAllByRole('menuitem').map((i) => i.textContent)).toEqual(['Poll']);
  await userEvent.click(screen.getByRole('menuitem', { name: 'Poll' }));
  const dialog = within(await screen.findByRole('dialog', { name: 'Show a poll' }));
  const link = dialog.getByRole('textbox', { name: 'Link to the poll' });
  await userEvent.type(link, `https://chat.example.org/messages/${other.data?.id ?? ''}`);
  await userEvent.click(dialog.getByRole('button', { name: 'Show' }));
  expect(await dialog.findByText(/no link to a poll of this conversation/)).toBeInTheDocument();
  await userEvent.clear(link);
  await userEvent.type(link, `https://chat.example.org/messages/${own.id}`);
  await userEvent.click(dialog.getByRole('button', { name: 'Show' }));
  const block = await seenBlock('Poll');
  await userEvent.click(await block.findByRole('radio', { name: 'June' }));
  await userEvent.click(block.getByRole('button', { name: 'Vote' }));
  expect(await block.findByText(/You voted for June\./)).toBeInTheDocument();
});

test('a document deleted while nothing shows it leaves this device, also one the backup brought back', async () => {
  const { id, field } = await created('Offsite');
  await write(field, 'By the lake.');
  await stored(id, 2);
  await waitFor(async () => {
    expect(await engineOf(ada).search('lake')).toHaveLength(1);
  });
  const restored = crypto.randomUUID();
  const elsewhere = { channelId: 'left', documentId: crypto.randomUUID() };
  const sender = { userId: ada, deviceId: 'laptop', verified: true };
  for (const of of [{ channelId: general, documentId: restored }, elsewhere])
    await engineOf(ada).keepSnapshot({ ...of, version: 1, hash: 'h', sender, plain: 'secret' });
  // Another page is open: nobody there hears of it.
  appOn(ada, `/channels/${engineering}`);
  await api.DELETE('/channel-documents/{documentId}', { params: { path: { documentId: id } } });
  expect(await engineOf(ada).keptDocuments(general)).toHaveLength(2);

  cleanup();
  renderPage(GoneWatch);
  mockSignInAs(ada);
  await waitFor(async () => {
    expect(await engineOf(ada).keptDocuments(general)).toEqual([]);
  });
  expect(await engineOf(ada).search('lake')).toEqual([]);
  // Of a conversation the person is not in it keeps what it has.
  expect(await engineOf(ada).keptDocuments('left')).toEqual([elsewhere.documentId]);
});

test('a proxy’s 404 is no word that a document is gone', async () => {
  const { id, field } = await created('Offsite');
  await write(field, 'By the lake.');
  await stored(id, 2);
  for (const foreign of [
    () => new HttpResponse('<html>Not here</html>', { status: 404 }),
    () => new HttpResponse(null, { status: 404 }),
    () => HttpResponse.json({ title: 'Not here', status: 404 }, { status: 404 }),
  ]) {
    server.use(mswHttp.get('*/channel-documents/:documentId', foreign));
    await expect(forgetGoneDocument(engineOf(ada), { channelId: general, id })).rejects.toThrow();
    expect(await engineOf(ada).keptDocuments(general)).toEqual([id]);
  }
});

test('who was removed from the conversation keeps what this device has of its document', async () => {
  const { id, field } = await created('Offsite');
  await write(field, 'By the lake.');
  await stored(id, 2);
  const missing = problem(404);
  // The page has the conversation from before, and hears of the document first.
  server.use(
    http.get('/channel-documents/{documentId}', ({ response }) =>
      response('default').json(missing, { status: 404 }),
    ),
    http.get('/channels/{channelId}', ({ response }) =>
      response('default').json(missing, { status: 404 }),
    ),
  );
  await forgetGoneDocument(engineOf(ada), { channelId: general, id });
  expect(await engineOf(ada).keptDocuments(general)).toEqual([id]);
  appOn(ada, at(id));
  expect(await screen.findByText('Document not found')).toBeInTheDocument();
  expect(await engineOf(ada).keptDocuments(general)).toEqual([id]);
});
