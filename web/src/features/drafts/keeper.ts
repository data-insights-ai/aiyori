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

/** A composer's place, whose text is the draft, and the time of the
 * account it is written by (accountSignal): with it every save ends. */
export type DraftPlace = Pick<ComposerContext, 'channelId' | 'threadRootId' | 'kept'> & {
  account: AbortSignal;
};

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

/** The saves under way, by account and place. */
const saves = new WeakMap<AbortSignal, Map<string, Promise<void>>>();

/** Resolves once no save of the place is under way, so a read of the
 * draft does not bring back what a save is about to replace. */
export async function saved(p: DraftPlace): Promise<void> {
  await saves.get(p.account)?.get(storedKey(p));
}

/**
 * Saves the text of a place as its draft, one save at a time: whoever asks
 * while one is under way is served by it, as it goes on until the server
 * holds the text as it is then. It waits for a message on its way, whose
 * text comes back should it fail, and tries again after a failure that may
 * pass; what the server refuses waits for the next change of the text. It
 * ends with the account the text was written by.
 */
export function save(client: QueryClient, p: DraftPlace): Promise<void> {
  const under = saves.get(p.account) ?? new Map<string, Promise<void>>();
  saves.set(p.account, under);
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
    more = await keepTrying(() => saveOnce(client, p), p.account);
  }
}

/** Saves the text as it is now; false when the server holds it already. A
 * text written before the draft could be read is saved with what the
 * server holds, never over it. What is kept here may be the next
 * account's after every wait, so each looks whether this one's ended. */
async function saveOnce(client: QueryClient, p: DraftPlace): Promise<boolean> {
  const { account } = p;
  if (p.kept.text().trim() === '' && storedAt(p) === undefined) return false;
  if (storedAt(p) === undefined) {
    const server = await readDraft(p.channelId, p.threadRootId, account);
    account.throwIfAborted();
    setStoredAt(p, server);
    if (server !== '') p.kept.replace(merged(p.kept.text(), undefined, server));
  }
  const text = p.kept.text();
  const before = storedAt(p);
  if (!unsaved(text, before)) return false;
  await saveDraft(client, bodyOf(p, text), account);
  const stored = text.trimEnd();
  setStoredAt(p, stored);
  // A read that began before the save would bring back the older text.
  await client.cancelQueries({ queryKey: draftKey(p.channelId, p.threadRootId) });
  account.throwIfAborted();
  client.setQueryData(draftKey(p.channelId, p.threadRootId), stored);
  return true;
}

export const bodyOf = (p: DraftPlace, text: string) => ({
  channelId: p.channelId,
  markdown: text,
  ...(p.threadRootId === undefined ? {} : { threadRootId: p.threadRootId }),
});
