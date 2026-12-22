// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Keeps the text of each place as the person's draft on the server, also
// once its composer is gone.
import type { QueryClient } from '@tanstack/react-query';

import { keepTrying } from '../../api/keepTrying';
import { readKept, writeKept } from '../../ui/keptState';
import type { ComposerContext } from '../slots';
import { draftKey, readDraft, saveDraft } from './queries';

/** How long the composer waits after the last keystroke before it saves
 * the draft; tests set it. */
export const draftTiming = { delay: 800 };

/** A composer's place, whose text is the draft. */
export type DraftPlace = Pick<ComposerContext, 'channelId' | 'threadRootId' | 'kept'>;

const storedKey = (p: DraftPlace) => `draft:${p.channelId}:${p.threadRootId ?? ''}`;

/** The text the server holds for the place as far as this page knows;
 * undefined until it was read. */
export const storedAt = (p: DraftPlace) => readKept(storedKey(p)) as string | undefined;
export const setStoredAt = (p: DraftPlace, text: string) => {
  writeKept(storedKey(p), text);
};

/** Whether the text is not what the server holds. The server keeps no
 * white space at the end, and no draft of white space alone. */
export const unsaved = (text: string, stored: string | undefined) =>
  text.trimEnd() !== (stored ?? '').trimEnd();

/**
 * The text of a place once the server's draft was read: the server's when
 * nothing was written here since the draft this page knew (`stored`), as
 * another device may have written on; else what was written here, after
 * the server's when it only adds to it or was typed before the draft came.
 */
export function merged(text: string, stored: string | undefined, server: string): string {
  if (server === (stored ?? '')) return text;
  if (!unsaved(text, stored)) return server;
  // Nothing there, or an earlier save of this text whose answer was lost.
  if (text.trimEnd().startsWith(server)) return text;
  if (stored) return text.startsWith(stored) ? server + text.slice(stored.length) : text;
  return text === '' ? server : `${server.trimEnd()}\n\n${text}`;
}

/** The saves under way, by query client and place. */
const saves = new WeakMap<QueryClient, Map<string, Promise<void>>>();

/** Resolves once no save of the place is under way, so a read of the
 * draft does not bring back what a save is about to replace. */
export async function saved(client: QueryClient, p: DraftPlace): Promise<void> {
  await saves.get(client)?.get(storedKey(p));
}

/**
 * Saves the text of a place as its draft, one save at a time: whoever asks
 * while one is under way is served by it, as it goes on until the server
 * holds the text as it is then. It waits for a message on its way, whose
 * text comes back should it fail, and tries again after a failure that may
 * pass; what the server refuses waits for the next change of the text.
 */
export function save(client: QueryClient, p: DraftPlace): Promise<void> {
  const under = saves.get(client) ?? new Map<string, Promise<void>>();
  saves.set(client, under);
  const key = storedKey(p);
  let run = under.get(key);
  if (!run) {
    run = saveUntilStored(client, p)
      .catch(() => undefined)
      .finally(() => under.delete(key));
    under.set(key, run);
  }
  return run;
}

async function saveUntilStored(client: QueryClient, p: DraftPlace) {
  let more = true;
  while (more) {
    await p.kept.settled();
    more = await keepTrying(() => saveOnce(client, p));
  }
}

/** Saves the text as it is now; false when the server holds it already. A
 * text written before the draft could be read is saved with what the
 * server holds, never over it. */
async function saveOnce(client: QueryClient, p: DraftPlace): Promise<boolean> {
  if (p.kept.text().trim() === '' && storedAt(p) === undefined) return false;
  if (storedAt(p) === undefined) {
    const server = await readDraft(p.channelId, p.threadRootId);
    setStoredAt(p, server);
    if (server !== '') p.kept.replace(merged(p.kept.text(), undefined, server));
  }
  const text = p.kept.text();
  const before = storedAt(p);
  if (!unsaved(text, before)) return false;
  await saveDraft(client, bodyOf(p, text));
  // Signed out meanwhile: nothing is kept of the person any more.
  if (storedAt(p) === undefined) return false;
  const stored = text.trimEnd();
  setStoredAt(p, stored);
  // A read that began before the save would bring back the older text.
  await client.cancelQueries({ queryKey: draftKey(p.channelId, p.threadRootId) });
  client.setQueryData(draftKey(p.channelId, p.threadRootId), stored);
  return true;
}

export const bodyOf = (p: DraftPlace, text: string) => ({
  channelId: p.channelId,
  markdown: text,
  ...(p.threadRootId === undefined ? {} : { threadRootId: p.threadRootId }),
});
