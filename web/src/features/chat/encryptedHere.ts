// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Whether a channel is end-to-end encrypted, as this browser holds it
// (docs/explanation/encryption.md, "In the browser"), and the one check every write of text
// the server reads into a channel passes (plainOnly).
import type { QueryClient } from '@tanstack/react-query';

import { api } from '../../api/client';
import { fail } from '../../api/problem';
import type { components } from '../../api/schema.gen';
import { accountSignal, meQuery, onForgetAccount } from '../identity';
import { slot } from '../slots';

type Channel = components['schemas']['Channel'];

/** The query keys of a channel and of the person's conversations. */
export const channelKey = (id: string) => ['chat', 'channel', id] as const;
export const mineKey = ['chat', 'channels'] as const;

/** What this browser keeps of a channel, asked while the server is asked
 * for it, so reading a channel takes no longer than the server's answer:
 * whether it is known encrypted here, and how to mark it so. */
interface KeptHere {
  sealed: boolean;
  mark: () => Promise<void>;
}

const nothingKept: KeptHere = { sealed: false, mark: () => Promise.resolve() };

/** The person signed in whose marks this page reads, for plainOrRefuse. */
let reader: string | undefined;
onForgetAccount(() => {
  reader = undefined;
});

/** One listener per query client, so reading the marks again adds none:
 * the channel's cached copies turn encrypted at once, for every reader of
 * the cache (the composer's actions, the draft, the pickers), and the
 * channel is read again. */
const listeners = new WeakMap<QueryClient, (channelId: string) => void>();

function listenerOf(client: QueryClient) {
  let onMarked = listeners.get(client);
  if (!onMarked) {
    onMarked = (channelId) => {
      client.setQueryData<Channel>(channelKey(channelId), (c) => c && { ...c, encrypted: true });
      client.setQueriesData<Channel[]>({ queryKey: mineKey }, (all) =>
        all?.map((c) => (c.id === channelId ? { ...c, encrypted: true } : c)),
      );
      void client.invalidateQueries({ queryKey: channelKey(channelId) });
    };
    listeners.set(client, onMarked);
  }
  return onMarked;
}

/** The channels marked encrypted on this browser, read with the person's
 * conversations; none where they cannot be read, and the server's word
 * stands for the list (a write still asks the marks, plainOrRefuse). */
export async function markedHere(client: QueryClient): Promise<ReadonlySet<string>> {
  const sealing = slot('sealing')[0];
  if (!sealing) return new Set();
  try {
    const me = await client.query({ ...meQuery, staleTime: 'static' });
    if (!me) return new Set();
    reader = me.id;
    return await sealing.openSealed(me.id, listenerOf(client));
  } catch {
    return new Set();
  }
}

/** Starts asking the person's marks on this browser about a channel. */
function keptHere(client: QueryClient, channelId: string): Promise<KeptHere> {
  const ask = async (): Promise<KeptHere> => {
    const sealing = slot('sealing')[0];
    if (!sealing) return nothingKept;
    const me = await client.query({ ...meQuery, staleTime: 'static' });
    // Signed out: no person's marks, and nothing is posted.
    if (!me) return nothingKept;
    reader = me.id;
    return {
      sealed: await sealing.knownSealed(me.id, channelId),
      mark: () => sealing.markSealed(me.id, channelId),
    };
  };
  const asked = ask();
  // Read only once the server answered; a failed read of the channel
  // leaves this unread.
  asked.catch(() => undefined);
  return asked;
}

/** Whether a channel is end-to-end encrypted, one-way: what the server
 * says, which marks it for good, or what this browser keeps of it, so a
 * server that later calls an encrypted channel plain gets no plain text
 * of it. */
async function encryptedHere(kept: Promise<KeptHere>, channel: Channel): Promise<boolean> {
  const here = await kept;
  if (channel.encrypted) {
    await here.mark();
    return true;
  }
  return here.sealed;
}

/** A channel by id, as getChannel shows it, encrypted as this browser
 * holds it. */
export const channelQuery = (channelId: string) => ({
  queryKey: channelKey(channelId),
  // No conversation (a reminder without one): nothing to ask.
  enabled: channelId !== '',
  queryFn: async ({ client }: { client: QueryClient }): Promise<Channel> => {
    const kept = keptHere(client, channelId);
    const { data, error, response } = await api.GET('/channels/{channelId}', {
      params: { path: { channelId } },
    });
    if (error) fail(error, response);
    return { ...data, encrypted: await encryptedHere(kept, data) };
  },
});

/** Refuses to send text the server reads into a channel that is not known
 * to be plain: an encrypted one, one still loading, or one marked encrypted
 * on this browser since it was read. Only "marked" is answered from memory;
 * "not marked" is confirmed with the marks themselves, so a mark another
 * tab or the worker set that this page has not heard of yet still holds.
 * It refuses too once the account that writes is signed in no more: what
 * follows would be written as the next one. */
export async function plainOrRefuse(channel: Channel | undefined, account = accountSignal()) {
  account.throwIfAborted();
  if (channel?.encrypted !== false) throw notPlain();
  const sealing = slot('sealing')[0];
  if (!sealing || reader === undefined) return;
  if (sealing.sealedNow(reader, channel.id) === true) throw notPlain();
  if (await answered(sealing.knownSealed(reader, channel.id))) throw notPlain();
  account.throwIfAborted();
}

/** How long a write waits for the marks to say a channel is not marked;
 * marks that cannot answer (a database that does not open) refuse the
 * write then, rather than hold it for good. */
export const plainTiming = { answerWithin: 2000 };

function answered(marked: Promise<boolean>): Promise<boolean> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const late = new Promise<never>((_, reject) => {
    timer = setTimeout(() => {
      reject(notPlain());
    }, plainTiming.answerWithin);
  });
  return Promise.race([marked, late]).finally(() => {
    clearTimeout(timer);
  });
}

const notPlain = () => new Error('not known to be a channel without end-to-end encryption');

/** plainOrRefuse for a channel by id, read as a channel page reads it
 * when this page has not yet. Every write of person-written text (or file
 * names) the server reads into a channel passes it. */
export async function plainOnly(client: QueryClient, channelId: string) {
  const account = accountSignal();
  const cached = client.getQueryData<Channel>(channelKey(channelId));
  await plainOrRefuse(
    cached ?? (await client.query({ ...channelQuery(channelId), staleTime: 'static' })),
    account,
  );
}

/** The same check from the cache alone, for a write that cannot wait (a
 * draft saved as the page goes away): the cache turns encrypted as soon
 * as this page hears of a mark. */
export function plainCached(client: QueryClient, channelId: string) {
  return client.getQueryData<Channel>(channelKey(channelId))?.encrypted === false;
}
