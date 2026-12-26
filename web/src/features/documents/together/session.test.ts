// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { EditorState } from '@tiptap/pm/state';
import type { Transaction } from '@tiptap/pm/state';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';

import { ProblemError, problemType, Unreachable } from '../../../api/problem';
import { documentSchema as schema, emptyDocument } from '../schema';
import { gathers, retryAfter, Session } from './session';
import type { Shelf } from './shelf';
import { type Kept, resume, standingOf, together } from './state';
import { Server } from './testing';

beforeEach(() => {
  vi.useFakeTimers();
});
afterEach(() => {
  vi.useRealTimers();
});

class Writer {
  state: EditorState;
  composing = false;
  isDestroyed = false;
  standings: string[] = [];
  shelf: Shelf;
  session: Session;

  constructor(server: Server, store: { kept?: Kept | undefined } = {}) {
    const { kept } = store;
    const confirmed = kept ? schema.nodeFromJSON(kept.confirmed) : server.doc;
    const version = kept?.version ?? server.commits.length;
    this.state = EditorState.create({
      doc: confirmed,
      plugins: [together({ version, confirmed })],
    });
    if (kept) this.dispatch(resume(this.state, kept));
    this.shelf = {
      get: () => store.kept,
      put: (k) => (store.kept = k),
      clear: () => {
        store.kept = undefined;
      },
      lasting: () => true,
      until: () => undefined,
    };
    this.session = new Session(
      () => this,
      server.wire,
      this.shelf,
      (s) => this.standings.push(s),
    );
  }

  dispatch = (tr: Transaction) => {
    this.state = this.state.apply(tr);
  };

  type(text: string) {
    this.dispatch(this.state.tr.insertText(text, 1));
    this.session.changed();
  }

  get text() {
    return this.state.doc.textContent;
  }
}

const settle = (ms = gathers) => vi.advanceTimersByTimeAsync(ms);

test('typing is sent as one commit and then saved', async () => {
  const server = new Server();
  const a = new Writer(server);
  a.type('b');
  a.type('a');
  expect(server.commits).toHaveLength(0);
  await settle();
  expect(server.doc.textContent).toBe('ab');
  expect(server.commits).toHaveLength(1);
  expect(a.standings).toEqual(['saving', 'saved']);
});

test('an event brings the commits of others, page by page', async () => {
  const server = new Server();
  const [a, b] = [new Writer(server), new Writer(server)];
  for (const word of ['c', 'b', 'a']) {
    a.type(word);
    await settle();
  }
  expect(b.text).toBe('');
  b.session.heard(3);
  await settle(0);
  expect(b.text).toBe('abc');
});

test('two who write at once end with the same text', async () => {
  const server = new Server();
  const [a, b] = [new Writer(server), new Writer(server)];
  a.type('one ');
  b.type('two ');
  await settle();
  a.session.heard();
  b.session.heard();
  await settle();
  expect(a.text).toBe(server.doc.textContent);
  expect(b.text).toBe(a.text);
  expect(a.text).toHaveLength(8);
});

test('a lost answer sends the same commit again, which counts once', async () => {
  const server = new Server();
  const a = new Writer(server);
  server.losing = true;
  a.type('once');
  await settle();
  expect(a.session.standing).toBe('offline');
  a.type('x');
  await settle(retryAfter[0]);
  await settle();
  expect(server.doc.textContent).toBe('xonce');
  expect(a.session.standing).toBe('saved');
});

test('what is unsent outlasts a reload', async () => {
  const server = new Server();
  const store: { kept?: Kept } = {};
  const a = new Writer(server, store);
  server.failing = new Unreachable(new Error('offline'));
  a.type('kept');
  await settle();
  expect(store.kept?.steps).toHaveLength(1);
  await a.session.close();
  server.failing = undefined;
  server.store({ version: 0, ref: 'other', steps: typed('other ') });

  const again = new Writer(server, store);
  expect(again.text).toBe('kept');
  again.session.heard();
  again.session.now();
  await settle();
  expect(again.text).toBe(server.doc.textContent);
  expect(again.text).toContain('kept');
  expect(again.text).toContain('other');
  expect(store.kept).toBeUndefined();
});

const typed = (text: string) =>
  EditorState.create({ doc: schema.nodeFromJSON(emptyDocument) })
    .tr.insertText(text, 1)
    .steps.map((s) => s.toJSON() as unknown);

test('a composition is neither sent nor changed until it ends', async () => {
  const server = new Server();
  const a = new Writer(server);
  a.composing = true;
  a.type('ni');
  server.store({ version: 0, ref: 'other', steps: typed('!') });
  a.session.heard(1);
  await settle();
  expect(server.commits).toHaveLength(1);
  expect(a.text).toBe('ni');
  a.composing = false;
  a.session.composed();
  await settle();
  expect(a.text).toBe(server.doc.textContent);
  expect(a.text).toHaveLength(3);
});

test.each([
  [403, 'forbidden', 'refused'],
  [413, 'too-large', 'refused'],
  [422, 'unprocessable', 'refused'],
  [409, 'document-outdated', 'outdated'],
  [409, 'document-newer', 'outdated'],
])('a refusal of %i %s ends the writing as %s and keeps the text', async (status, type, as) => {
  const server = new Server();
  const store: { kept?: Kept } = {};
  const a = new Writer(server, store);
  server.failing = new ProblemError(status, type, undefined, problemType(type));
  a.type('mine');
  await settle();
  await settle(60_000);
  expect(a.session.standing).toBe(as);
  expect(a.text).toBe('mine');
  expect(store.kept).toBeDefined();
});

/** Writes "mine", whose sending is answered with a 404 of the type. */
async function writtenTo404(type?: string) {
  const server = new Server();
  const store: { kept?: Kept } = {};
  const a = new Writer(server, store);
  a.type('mine');
  server.failing = new ProblemError(404, 'Not found', undefined, type);
  await settle();
  return { a, store };
}

test('a document the person may not read any more leaves nothing on the device', async () => {
  const { a, store } = await writtenTo404(problemType('not-found'));
  a.session.now();
  expect(a.session.standing).toBe('gone');
  expect(a.text).toBe('mine');
  expect(store.kept).toBeUndefined();
});

test('a 404 that is not the server’s word on the document keeps the edits and tries again', async () => {
  const { a, store } = await writtenTo404();
  expect(a.session.standing).toBe('offline');
  expect(store.kept?.steps).toHaveLength(1);
  await a.session.close();
  expect(store.kept?.steps).toHaveLength(1);
});

test('edits too old for the server to move go again once this browser moved them', async () => {
  const server = new Server();
  const [a, b] = [new Writer(server), new Writer(server)];
  server.failing = new Unreachable(new Error('offline'));
  a.type('mine');
  await settle();
  server.failing = undefined;
  server.keepsUp = 1;
  for (const word of ['c', 'b', 'a']) {
    b.type(word);
    await settle();
  }
  a.session.now();
  await settle(2000);
  expect(a.session.standing).toBe('saved');
  expect(a.text).toBe(server.doc.textContent);
  expect(a.text).toContain('mine');
  expect(server.commits).toHaveLength(4);
});

test('a commit given up that got in after all is not sent twice', async () => {
  const server = new Server();
  const a = new Writer(server);
  const send = vi.spyOn(server.wire, 'send').mockImplementationOnce((c) => {
    // An earlier request with it, whose answer was lost, ends only now.
    server.store(c);
    return Promise.reject(
      new ProblemError(409, 'Behind', undefined, problemType('document-behind')),
    );
  });
  a.type('mine');
  await settle(2000);
  expect(send).toHaveBeenCalledTimes(1);
  expect(server.doc.textContent).toBe('mine');
  expect(a.text).toBe('mine');
  expect(a.session.standing).toBe('saved');
});

test('a page that closes sends what was written while a commit was under way', async () => {
  const server = new Server();
  const store: { kept?: Kept } = {};
  const a = new Writer(server, store);
  a.type('first ');
  vi.advanceTimersByTime(gathers);
  a.type('second ');
  const closed = a.session.close();
  a.isDestroyed = true;
  await vi.advanceTimersByTimeAsync(0);
  await closed;
  expect(server.doc.textContent).toBe('second first ');
  expect(store.kept).toBeUndefined();
});

test('a page shown again at once sends what the device kept a single time', async () => {
  const server = new Server();
  const store: { kept?: Kept } = {};
  const offline = new Writer(server, store);
  offline.type('kept');
  server.failing = new Unreachable(new Error('offline'));
  await offline.session.close();
  server.failing = undefined;

  const a = new Writer(server, store);
  const send = vi.spyOn(server.wire, 'send');
  a.session.now();
  const closed = a.session.close();
  a.session.cancel();
  const again = new Session(
    () => a,
    server.wire,
    a.shelf,
    () => undefined,
  );
  again.now();
  await settle();
  await closed;
  expect(send).toHaveBeenCalledTimes(1);
  expect(again.standing).toBe('saved');
  expect(a.text).toBe('kept');
  expect(server.doc.textContent).toBe('kept');
});

test('a page that closes without a connection leaves its edits on the device', async () => {
  const server = new Server();
  const store: { kept?: Kept } = {};
  const a = new Writer(server, store);
  a.type('first ');
  server.failing = new Unreachable(new Error('offline'));
  await a.session.close();
  expect(store.kept?.steps).toHaveLength(1);
  // It may not read the document any more: nothing stays.
  const b = new Writer(server, store);
  server.failing = new ProblemError(404, 'Not found', undefined, problemType('not-found'));
  await b.session.close();
  expect(store.kept).toBeUndefined();
});

test('too many requests are tried again, later each time', async () => {
  const server = new Server();
  const a = new Writer(server);
  server.failing = new ProblemError(429, 'Rate limited');
  a.type('patient');
  await settle();
  expect(a.session.standing).toBe('offline');
  server.failing = undefined;
  await settle(retryAfter[0]);
  await settle();
  expect(standingOf(a.state).unconfirmed).toHaveLength(0);
  expect(a.standings.at(-1)).toBe('saved');
});

test('an edit waits while members choose a text, and goes once they did', async () => {
  const server = new Server();
  const a = new Writer(server);
  server.failing = new ProblemError(409, 'Unsettled', undefined, problemType('document-unsettled'));
  a.type('a');
  await settle();
  expect(a.session.standing).toBe('held');
  // It asks nobody again by itself.
  server.failing = undefined;
  await settle(60_000);
  expect(server.commits).toHaveLength(0);
  a.session.now();
  await settle();
  expect(server.doc.textContent).toBe('a');
  expect(a.standings.at(-1)).toBe('saved');
});
