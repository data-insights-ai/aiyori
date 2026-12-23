// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Writing together, simulated: browsers that type, undo, send, lose answers
// and fall behind, against a server that orders commits by the shared rule.
import { history, redo, undo } from '@tiptap/pm/history';
import { type Node, Node as PMNode } from '@tiptap/pm/model';
import { EditorState } from '@tiptap/pm/state';
import type { Step } from '@tiptap/pm/transform';
import { expect, test } from 'vitest';

import { documentSchema as schema, emptyDocument } from '../schema';
import { randomEdit, seeded } from './edits.testutil';
import { keep, receive, resume, sendable, standingOf, together } from './state';
import { applySteps, type Commit, moveOver } from '../steps';

const empty = PMNode.fromJSON(schema, emptyDocument);

/** The server's part: it moves a commit over what came since. */
class Server {
  doc: Node = empty;
  log: Commit[] = [];
  constructor(readonly ordersOnly = false) {}

  take(c: Commit) {
    if (this.log.some((x) => x.ref === c.ref)) return;
    if (this.ordersOnly && c.version !== this.log.length) return;
    const since = this.log.slice(c.version).flatMap((x) => x.steps);
    const { doc, kept } = moveOver(this.doc, c.steps, since);
    this.doc = doc;
    this.log.push({ version: this.log.length + 1, ref: c.ref, steps: kept.map((k) => k.step) });
  }
}

class Browser {
  state = EditorState.create({
    doc: empty,
    plugins: [history(), together({ version: 0, confirmed: empty })],
  });
  constructor(
    readonly server: Server,
    readonly name: string,
  ) {}
  #refs = 0;

  edit(steps: readonly Step[]) {
    const { tr } = this.state;
    for (const s of steps) tr.step(s);
    this.state = this.state.apply(tr);
  }

  send(lost = false) {
    const next = sendable(this.state, () => `${this.name}${String(this.#refs++)}`);
    if (!next) return;
    if (next.tr) this.state = this.state.apply(next.tr);
    if (!lost) this.server.take(next.commit);
  }

  hear(most = Infinity) {
    for (let n = 0; n < most; n++) {
      const commit = this.server.log[standingOf(this.state).version];
      if (!commit) return;
      this.state = this.state.apply(receive(this.state, commit, this.server.ordersOnly));
    }
  }

  reload() {
    const kept = JSON.parse(JSON.stringify(keep(this.state))) as ReturnType<typeof keep>;
    const doc = PMNode.fromJSON(schema, kept.confirmed);
    const fresh = EditorState.create({
      doc,
      plugins: [history(), together({ version: kept.version, confirmed: doc })],
    });
    this.state = fresh.apply(resume(fresh, kept));
  }
}

function session(seed: number, ordersOnly: boolean) {
  const random = seeded(seed);
  const server = new Server(ordersOnly);
  const all = ['a', 'b', 'c'].map((n) => new Browser(server, n));
  for (let k = 0; k < 120; k++) {
    const b = all[Math.floor(random() * 3)] as Browser;
    const x = random();
    if (x < 0.5) b.edit(randomEdit(b.state.doc, random));
    else if (x < 0.55) safely(() => undo(b.state, (tr) => (b.state = b.state.apply(tr))));
    else if (x < 0.57) safely(() => redo(b.state, (tr) => (b.state = b.state.apply(tr))));
    else if (x < 0.75) b.send(random() < 0.2);
    else if (x < 0.77) b.reload();
    else b.hear(1 + Math.floor(random() * 4));
  }
  for (let k = 0; k < 60; k++) {
    for (const b of all) {
      b.hear();
      b.send();
      b.hear();
    }
  }
  return { server, all };
}

/** The history can throw on a selection it remembers in text that is gone
 * (the editor's own undo catches it too, DocumentUndo). */
function safely(command: () => boolean) {
  try {
    command();
  } catch (e) {
    expect(e).toBeInstanceOf(RangeError);
  }
}

// SESSIONS=6000 for a long run by hand.
const sessions = Number(process.env.SESSIONS ?? 60);
test.each([
  ['the server moves steps', false],
  ['a sealed document, whose server only orders', true],
])('every browser ends with the server’s document: %s', (_, ordersOnly) => {
  for (let seed = 0; seed < sessions; seed++) {
    const { server, all } = session(seed, ordersOnly);
    if (ordersOnly)
      server.doc = applySteps(
        empty,
        server.log.flatMap((c) => c.steps),
      );
    server.doc.check();
    for (const b of all) {
      expect(standingOf(b.state).unconfirmed, `seed ${String(seed)}`).toHaveLength(0);
      expect(b.state.doc.toJSON(), `seed ${String(seed)}`).toEqual(server.doc.toJSON());
    }
  }
});

test('the server’s schema is the editor’s', async () => {
  const plain = (spec: object) =>
    JSON.parse(
      JSON.stringify(spec, (_, v: unknown) => (typeof v === 'function' ? undefined : v)),
    ) as object;
  const list = (of: { forEach: (f: (name: string, spec: object) => void) => void }) => {
    const out: object[] = [];
    of.forEach((name, spec) => out.push({ name, ...plain(spec) }));
    return out;
  };
  const { nodes, marks } = schema.spec as unknown as Record<
    'nodes' | 'marks',
    Parameters<typeof list>[0]
  >;
  const file = { topNode: 'doc', nodes: list(nodes), marks: list(marks) };
  await expect(`${JSON.stringify(file, null, 1)}\n`).toMatchFileSnapshot(`${engine}/schema.json`);
});

// Histories the Go server must replay to the same steps and document.
test('the server moves steps by the same rule', async () => {
  const lines = Array.from({ length: 40 }, (_, seed) => {
    const random = seeded(seed + 1000);
    const server = new Server();
    const docs = [empty];
    const sent: object[] = [];
    for (let k = 0; k < 40; k++) {
      const version = Math.max(0, docs.length - 1 - Math.floor(random() * 6));
      let doc = docs[version] as Node;
      const steps: Step[] = [];
      for (let n = 0; n <= random() * 3; n++) {
        const edit = randomEdit(doc, random);
        doc = applySteps(doc, edit);
        steps.push(...edit);
      }
      if (steps.length === 0) continue;
      server.take({ version, ref: String(k), steps });
      docs.push(server.doc);
      sent.push({ version, steps, kept: server.log.at(-1)?.steps.length });
    }
    return JSON.stringify({ seed, commits: sent, doc: server.doc });
  });
  await expect(`${lines.join('\n')}\n`).toMatchFileSnapshot(`${engine}/testdata/histories.jsonl`);
});

const engine = '../../../../../internal/modules/documents/internal/engine';
