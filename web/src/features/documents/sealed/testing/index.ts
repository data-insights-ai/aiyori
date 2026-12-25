// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Members' devices with the real encryption, and a server in memory that
// orders a sealed document's entries by the server's rules
// (internal/modules/documents/sealed.go), or lies about them.
import type { Client } from '../../../encryption/crypto/client';
import { World, person, text } from '../../../encryption/crypto/testing';
import { documentSchema as schema } from '../../schema';
import { SealedDocument } from '../document';
import type { SealedEngine } from '../follower';
import type { About, NewEntry, SealedServer, StoredEntry } from '../server';
import { type Text, writeText } from '../text';
import { problem } from '../writer';

const paragraph = (words: string) =>
  schema.node('paragraph', null, words === '' ? [] : [schema.text(words)]);

export const said = (title: string, ...words: string[]): Text => ({
  title,
  doc: schema.node('doc', null, words.map(paragraph)),
});

/** A document's title and paragraphs, as a device shows them. */
export const reads = (d: SealedDocument) => {
  const text = d.shown().stood?.held.text;
  return text && [text.title, ...text.doc.children.map((n) => n.textContent)];
};

/** What the server keeps of the document: a copy is a fork. */
export class Listed {
  entries: StoredEntry[] = [];
  objections: StoredEntry[] = [];
  due = false;
  /** The epoch the newest snapshot was sealed in. */
  epoch = 0;

  fork(): Listed {
    const other = new Listed();
    other.entries = [...this.entries];
    other.objections = [...this.objections];
    other.epoch = this.epoch;
    return other;
  }
}

/** The channel with its members' devices and one document in it. */
export class Channel {
  readonly channelId = crypto.randomUUID();
  readonly documentId = crypto.randomUUID();
  readonly world = new World();
  readonly listed = new Listed();
  /** People whose identity key changed: no device trusts what theirs sealed. */
  readonly distrusted = new Set<string>();
  /** Runs before the server hears of a person's entry. */
  before: ((by: Person, kind: NewEntry['kind']) => Promise<void>) | undefined;

  private constructor() {}

  /** Alice, who makes the document, and the others; `later` are members no
   * one added to the group yet. */
  static async with(names: string[], later: string[] = []) {
    const channel = new Channel();
    const people = [];
    for (const name of [...names, ...later]) people.push(await person(channel.world, name));
    channel.world.members.set(channel.channelId, new Set(people.map((p) => p.userId)));
    const [first, ...others] = people;
    if (!first) throw new Error('nobody');
    await first.device.send(channel.channelId, text('hello'));
    for (const p of others.slice(0, names.length - 1))
      await first.device.invite(channel.channelId, p.userId);
    const plain = writeText(said('Plan', 'one'));
    await channel.put(first, 'snapshot', plain, { version: 0, previous: '' });
    return { channel, people };
  }

  /** The document as a person's device has it, from a server's list. */
  on(p: Person, listed = this.listed): SealedDocument {
    const { channelId, documentId } = this;
    const server = this.server(p, listed);
    return new SealedDocument({
      channelId,
      documentId,
      messageId: 'message',
      engine: { ...engineOf(p.device), openEntries: (c, e) => this.#open(p, c, e) },
      server,
    });
  }

  async #open(p: Person, channelId: string, entries: readonly string[]) {
    const all = await p.device.documents.open(channelId, entries);
    return all.map((o) =>
      'sender' in o && this.distrusted.has(o.sender.userId)
        ? { ...o, sender: { ...o.sender, verified: false } }
        : o,
    );
  }

  /** Makes a person's device one that never had the document. */
  async loses(p: Person) {
    await p.store.delete(`docText:${this.channelId}:${this.documentId}`);
  }

  /** Seals an entry as a device that keeps to no rule does. */
  async put(
    p: Person,
    kind: NewEntry['kind'],
    plain: string,
    {
      listed = this.listed,
      ...over
    }: {
      version: number;
      previous: string;
      others?: string[];
      names?: string;
      schema?: number;
      listed?: Listed;
    },
  ) {
    const ref = crypto.randomUUID();
    const head = {
      kind,
      documentId: this.documentId,
      ref,
      schema: 2,
      others: [],
      ...over,
    };
    const { sealed, hash } = await p.device.documents.seal(this.channelId, head, plain);
    const entry = { version: over.version + 1, kind, ref, by: p.userId, at: '', sealed };
    listed.entries.push(entry);
    return { ...entry, hash };
  }

  server(p: Person, listed: Listed): SealedServer {
    const stale = (epoch: number) =>
      this.world.groups.get(this.channelId)?.epoch !== epoch ||
      this.world.strays(this.channelId).length > 0;
    const newest = () => listed.entries.at(-1)?.version ?? 0;
    const about = (): About => {
      const last = listed.entries.findLast((e) => e.kind === 'snapshot' || e.kind === 'settling');
      const snapshot = listed.entries.findLast((e) => e.kind === 'snapshot')?.version ?? 0;
      const contested =
        last?.kind === 'snapshot' && listed.objections.some((o) => o.version === snapshot);
      return { version: newest(), snapshot, contested, due: listed.due };
    };
    const order = ({ epoch, ...e }: NewEntry): Promise<StoredEntry> => {
      const { contested, snapshot } = about();
      const settled = listed.entries.some((x) => x.kind === 'settling' && x.version > snapshot);
      const refused = (name: string) => Promise.reject(problem(name));
      const known = listed.entries.find((x) => x.ref === e.ref);
      if (known) return Promise.resolve(known);
      if (stale(epoch)) return refused('stale-epoch');
      const entry = { ...e, by: p.userId, at: '' };
      if (e.kind === 'objection') {
        const had = listed.objections.some((o) => o.version === e.version && o.by === p.userId);
        if (e.version !== snapshot || had || settled) return refused('document-behind');
        listed.objections.push(entry);
        return Promise.resolve(entry);
      }
      if (e.version !== newest()) return refused('document-behind');
      const over = e.kind === 'commit' || (e.kind === 'snapshot' && epoch === listed.epoch);
      if (contested && over) return refused('document-unsettled');
      if (!contested && e.kind === 'settling') return refused('document-behind');
      listed.entries.push({ ...entry, version: e.version + 1 });
      if (e.kind === 'snapshot') Object.assign(listed, { due: false, epoch });
      return Promise.resolve({ ...entry, version: e.version + 1 });
    };
    return {
      about: () => Promise.resolve(about()),
      entries: (after) =>
        Promise.resolve(listed.entries.filter((e) => e.version > after).slice(0, 2)),
      objections: (version) =>
        Promise.resolve(listed.objections.filter((o) => o.version === version)),
      send: async (e) => {
        await this.before?.(p, e.kind);
        return order(e);
      },
    };
  }
}

export type Person = Awaited<ReturnType<typeof person>>;

export const engineOf = ({ documents }: Client): SealedEngine => ({
  openEntries: (c, entries) => documents.open(c, entries),
  sealEntry: (c, head, plain) => documents.seal(c, head, plain),
  groupPlace: (c) => documents.place(c),
  documentText: (c, d) => documents.texts.text(c, d),
  keepDocument: (t, line) => documents.texts.keep(t, line),
  keepSnapshot: (s) => documents.texts.keepSnapshot(s),
  forgetDocument: (c, d) => documents.texts.forget(c, d),
});

/** Types words at the end of the first paragraph. */
export async function type(d: SealedDocument, words: string) {
  const held = d.shown().stood?.held;
  if (!held) throw new Error('no text');
  const at = (held.text.doc.firstChild?.nodeSize ?? 2) - 1;
  const step = {
    stepType: 'replace',
    from: at,
    to: at,
    slice: { content: [{ type: 'text', text: words }] },
  };
  return d.wire.send({ version: held.version, ref: crypto.randomUUID(), steps: [step] });
}
