// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// What this device keeps of sealed documents, in its sealed store: the text
// as far as it accepted it, the edits not sent yet, and the snapshots it
// opened, which are the versions a person sees and go to the key backup as
// messages do.
import type { Sender } from '../payload';
import { type Store, getJson, putJson } from '../store';

/** A document as far as this device accepted it. What it is made of is the
 * documents feature's; here only what keeping and searching it takes. */
export interface KeptText {
  channelId: string;
  documentId: string;
  /** The message that shows the document, a hit of the search. */
  messageId: string;
  version: number;
  /** The hash of the entry that made the version. */
  hash: string;
  /** The text without its form, for the search on this device. */
  words: string;
  state: unknown;
  /** The server said the document is gone: the text is erased, and this
   * remembers that there was one, so another under its id is not taken for
   * the first. */
  deleted?: boolean;
}

/** A snapshot this device opened. */
export interface KeptSnapshot {
  channelId: string;
  documentId: string;
  version: number;
  hash: string;
  sender: Sender;
  plain: string;
}

const textKey = (channelId: string, documentId = '') => `docText:${channelId}:${documentId}`;
const snapshotKey = (channelId: string, documentId: string, hash = '') =>
  `docSnapshot:${channelId}:${documentId}:${hash}`;
const draftKey = (channelId: string, documentId: string, slot = '') =>
  `docDraft:${channelId}:${documentId}:${slot}`;

export class DocumentTexts {
  constructor(
    private readonly store: Store,
    private readonly backup: (s: KeptSnapshot) => Promise<void>,
  ) {}

  text(channelId: string, documentId: string) {
    return getJson<KeptText>(this.store, textKey(channelId, documentId));
  }

  /** Keeps a text unless this device has a later one. line: the hashes of
   * the entries it followed. Where what this device has is not among them,
   * the server showed two of this person's windows different entries: it
   * answers false and keeps the first. So it does with a deleted one.
   * Without a line, the person let go of what it had, or members chose a
   * text. */
  async keep(t: KeptText, line?: readonly string[]): Promise<boolean> {
    const had = line && (await this.text(t.channelId, t.documentId));
    if (had?.deleted) return false;
    if (had && had.version <= t.version && had.hash !== t.hash)
      if (had.version === t.version || !line.includes(had.hash)) return false;
    if (!had || had.version <= t.version)
      await putJson(this.store, textKey(t.channelId, t.documentId), t);
    return true;
  }

  /** The texts kept, of one channel or all. */
  async *texts(channelId?: string): AsyncGenerator<KeptText> {
    const prefix = channelId ? textKey(channelId) : 'docText:';
    for (const key of await this.store.keys(prefix)) {
      const t = await getJson<KeptText>(this.store, key);
      if (t && !t.deleted) yield t;
    }
  }

  /** The documents of a channel this device has anything of, those it
   * erased left out. */
  async kept(channelId: string): Promise<string[]> {
    const ids = new Set<string>();
    for (const kind of ['docText:', 'docSnapshot:', 'docDraft:'])
      for (const key of await this.store.keys(`${kind}${channelId}:`))
        ids.add(key.split(':')[2] ?? '');
    for (const id of ids) if ((await this.text(channelId, id))?.deleted) ids.delete(id);
    return [...ids];
  }

  /** Whether this device ever had anything of a document with this id, in
   * whichever channel. */
  async knows(documentId: string): Promise<boolean> {
    for (const kind of ['docText:', 'docSnapshot:', 'docDraft:'])
      for (const key of await this.store.keys(kind))
        if (key.split(':')[2] === documentId) return true;
    return false;
  }

  async keepSnapshot(s: KeptSnapshot) {
    const key = snapshotKey(s.channelId, s.documentId, s.hash);
    if (await this.store.get(key)) return;
    await putJson(this.store, key, s);
    await this.backup(s);
  }

  /** The snapshots kept of a document; those of versions the
   * server does not list any more, whose period is over, are let go. */
  async snapshots(
    channelId: string,
    documentId: string,
    listed: readonly number[],
  ): Promise<KeptSnapshot[]> {
    const out: KeptSnapshot[] = [];
    for (const key of await this.store.keys(snapshotKey(channelId, documentId))) {
      const s = await getJson<KeptSnapshot>(this.store, key);
      if (s && listed.includes(s.version)) out.push(s);
      else await this.store.delete(key);
    }
    return out;
  }

  /** Takes snapshots from the key backup; one kept already stays, and
   * a deleted document's stay away. */
  async restore(entries: KeptSnapshot[]) {
    for (const s of entries) {
      const key = snapshotKey(s.channelId, s.documentId, s.hash);
      if (await this.store.get(key)) continue;
      if (!(await this.text(s.channelId, s.documentId))?.deleted) await putJson(this.store, key, s);
    }
  }

  /** Edits not sent yet, one slot per window; undefined clears it. */
  async keepDraft(channelId: string, documentId: string, slot: string, draft?: string) {
    const key = draftKey(channelId, documentId, slot);
    if (draft === undefined) await this.store.delete(key);
    else await putJson(this.store, key, draft);
  }

  draft(channelId: string, documentId: string, slot: string) {
    return getJson<string>(this.store, draftKey(channelId, documentId, slot));
  }

  /** Erases what a deleted document said; that this device had it stays,
   * and up to which version, also where only snapshots or edits were left. */
  async forget(channelId: string, documentId: string) {
    const drafts = await this.store.keys(draftKey(channelId, documentId));
    const snapshots = await this.store.keys(snapshotKey(channelId, documentId));
    let had: Pick<KeptText, 'version' | 'hash'> | undefined = await this.text(
      channelId,
      documentId,
    );
    if (!had) {
      for (const key of snapshots) {
        const s = await getJson<KeptSnapshot>(this.store, key);
        if (s && s.version > (had?.version ?? -1)) had = s;
      }
      if (drafts.length > 0) had ??= { version: 0, hash: '' };
    }
    if (had) {
      const { version, hash } = had;
      const said = { messageId: '', words: '', state: null, deleted: true };
      const erased: KeptText = { channelId, documentId, version, hash, ...said };
      await putJson(this.store, textKey(channelId, documentId), erased);
    }
    for (const key of [...snapshots, ...drafts]) await this.store.delete(key);
  }
}
