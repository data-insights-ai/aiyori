// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The edits of a sealed document not sent yet: with the text they were made
// on, in the crypto worker's sealed store, never in the browser's plain one.
import { type Kept, type Shelf, type Slots, takeLeft, takeShelf, type Wire } from '../together';
import type { OpenDocument } from './openDocument';

interface Draft {
  kept: Kept;
  /** The document at the version the edits are on. */
  at: unknown;
}

/** The text each shelf's edits were made on, to open the document with. */
const textOf = new WeakMap<Shelf, () => unknown>();

/** The text a shelf's edits were made on; undefined without edits. */
export const draftOf = (shelf: Shelf): unknown => textOf.get(shelf)?.();

function slotsOf(open: OpenDocument): Slots {
  const { channelId, id } = open.of;
  const read = async (key: string) => {
    const draft = await open.engine.documentDraft(channelId, id, key);
    return draft === undefined ? undefined : (JSON.parse(draft) as Draft);
  };
  return {
    filled: async (key) => (await read(key)) !== undefined,
    shelf: async (key, works) => {
      let draft = await read(key);
      let lasting = true;
      const write = (next: Draft | undefined) => {
        draft = next;
        const written = open.engine
          .keepDocumentDraft(channelId, id, key, next && JSON.stringify(next))
          .then(
            () => {
              lasting = true;
            },
            () => {
              lasting = false;
            },
          );
        works.push(written);
      };
      const shelf: Shelf = {
        get: () => draft?.kept,
        put: (kept) => {
          const same = draft?.kept.version === kept.version ? draft.at : undefined;
          const at = same ?? open.text.at(kept.version);
          if (at === undefined) lasting = false;
          else write({ kept, at });
        },
        clear: () => {
          if (draft) write(undefined);
        },
        lasting: () => lasting,
        until: (work) => {
          works.push(work);
        },
      };
      textOf.set(shelf, () => draft?.at);
      return shelf;
    },
  };
}

export const takeDraft = (open: OpenDocument, person: string, until: AbortSignal) =>
  takeShelf(person, open.of.id, until, slotsOf(open));

/** What the editor needs of a sealed document (useDocumentEditor). */
export const sealedText = (open: OpenDocument, person: string) => ({
  wire: open.text.wire as Wire,
  shows: (text: NonNullable<OpenDocument['onScreen']>) => {
    open.onScreen = text;
    return () => {
      if (open.onScreen === text) open.onScreen = undefined;
    };
  },
  follow: (listener: (version: number, writable: boolean) => void) =>
    open.subscribe(() => {
      const { stood, phase } = open.state().shown;
      if (stood) listener(stood.held.version, phase === 'following');
    }),
  takeLeft: (until: AbortSignal) => takeLeft(person, open.of.id, until, slotsOf(open)),
  wireOf: async (shelf: Shelf) => {
    const apart = open.fresh();
    await apart.load(draftOf(shelf));
    return apart.wire as Wire;
  },
});
