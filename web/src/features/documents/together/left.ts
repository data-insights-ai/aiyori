// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { EditorState } from '@tiptap/pm/state';

import { ProblemError } from '../../../api/problem';
import { documentSchema } from '../schema';
import { Session, type Surface, type Wire } from './session';
import { type Shelf, takeLeft } from './shelf';
import { resume, together } from './state';

/** Sends what other tabs, closed since, left on this device, without
 * showing it: the open document hears of it as of anyone's edits. What the
 * server does not take stays, and the next page that opens the document
 * says so. Answers whether it refused any, so it is not asked again. */
export async function sendLeft(
  person: string,
  documentId: string,
  wire: Wire,
  guarded: (shelf: Shelf) => Shelf,
): Promise<boolean> {
  let refused = false;
  // Held until all were tried, so none is taken twice.
  const open = new AbortController();
  try {
    for (;;) {
      const shelf = await takeLeft(person, documentId, open.signal);
      const kept = shelf?.get();
      if (!shelf || !kept) return refused;
      const confirmed = documentSchema.nodeFromJSON(kept.confirmed);
      const start = EditorState.create({
        doc: confirmed,
        plugins: [together({ version: kept.version, confirmed })],
      });
      const surface: Surface = {
        state: start.apply(resume(start, kept)),
        dispatch: () => undefined,
        composing: false,
        isDestroyed: false,
      };
      let last: unknown;
      const noting: Wire = {
        ...wire,
        send: async (commit) => {
          last = undefined;
          try {
            return await wire.send(commit);
          } catch (error) {
            last = error;
            throw error;
          }
        },
      };
      await new Session(
        () => surface,
        noting,
        guarded(shelf),
        () => undefined,
      ).close();
      if (shelf.get() && last instanceof ProblemError && last.status < 500 && last.status !== 429)
        refused = true;
    }
  } finally {
    open.abort();
  }
}
