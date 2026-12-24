// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { EditorState } from '@tiptap/pm/state';

import { documentSchema as schema, emptyDocument } from '../schema';
import { asNames, asNew } from './asNew';
import { Session } from './session';
import { maxBytes, resume, sizeOf, standingOf, together } from './state';
import { Server } from './testing';

const paragraph = (text: string) => schema.node('paragraph', null, text ? [schema.text(text)] : []);

/** Sends a text as the new document's page does; answers the server. */
async function brought(text: ReturnType<typeof paragraph>[]) {
  const doc = schema.node('doc', null, text);
  const confirmed = schema.nodeFromJSON(emptyDocument);
  const start = EditorState.create({
    doc: confirmed,
    plugins: [together({ version: 0, confirmed })],
  });
  const server = new Server();
  const sizes: number[] = [];
  const surface = {
    state: start.apply(resume(start, asNew(doc))),
    dispatch: () => undefined,
    composing: false,
    isDestroyed: false,
  };
  expect(surface.state.doc.eq(doc)).toBe(true);
  const shelf = {
    get: () => undefined,
    put: () => undefined,
    clear: () => undefined,
    lasting: () => true,
    until: () => undefined,
  };
  const wire = {
    ...server.wire,
    send: (c: Parameters<typeof server.wire.send>[0]) => {
      sizes.push(sizeOf(c.steps));
      return server.wire.send(c);
    },
  };
  await new Session(
    () => surface,
    wire,
    shelf,
    () => undefined,
  ).close();
  expect(server.doc.eq(doc)).toBe(true);
  return sizes;
}

test('a text is written into a new document whole, also an empty one', async () => {
  expect(await brought([paragraph('One'), paragraph(''), paragraph('Three')])).toHaveLength(1);
  expect(await brought([paragraph('')])).toHaveLength(1);
});

test('a long text goes in commits the server takes', async () => {
  const sizes = await brought(
    Array.from({ length: 400 }, (_, i) => paragraph(`${String(i)} ${'ä'.repeat(700)}`)),
  );
  expect(sizes.length).toBeGreaterThan(2);
  for (const size of sizes) expect(size).toBeLessThan(maxBytes * 1.05);
});

test('a copy names those it mentioned and mentions only who is gone', () => {
  const mention = schema.node('mention', { id: 'u1' });
  const gone = schema.node('mention', { id: 'u2' });
  const quote = schema.node('blockquote', null, [
    schema.node('paragraph', null, [schema.text('ask '), mention, schema.text(' today'), gone]),
  ]);
  const doc = schema.node('doc', null, [quote, paragraph('One')]);
  const copy = doc.copy(asNames(doc.content, (id) => (id === 'u1' ? 'Ada' : undefined)));
  copy.check();
  expect(copy.toJSON()).toEqual(
    schema
      .node('doc', null, [
        schema.node('blockquote', null, [
          schema.node('paragraph', null, [schema.text('ask @Ada today'), gone]),
        ]),
        paragraph('One'),
      ])
      .toJSON(),
  );
});

test('one block larger than a commit goes alone', () => {
  const confirmed = schema.nodeFromJSON(emptyDocument);
  const start = EditorState.create({
    doc: confirmed,
    plugins: [together({ version: 0, confirmed })],
  });
  const doc = schema.node('doc', null, [paragraph('x'.repeat(maxBytes + 1)), paragraph('y')]);
  const state = start.apply(resume(start, asNew(doc)));
  expect(standingOf(state).unconfirmed).toHaveLength(2);
});
