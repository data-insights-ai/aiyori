// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Whether a channel is end-to-end encrypted is one-way on this browser
// (docs/explanation/encryption.md, "In the browser"): the server's word, or the person's
// marks here, set when the server called a channel encrypted and whenever
// a device stores or drops a group of one. The page reads only the marks,
// never the crypto worker's store, so a channel loads without the engine.
import { onForgetAccount } from '../identity';
import { type Marks, MemoryMarks, indexedDbMarks, sealedTopic } from './crypto/store';
import { isForgotten } from './forgottenDevice';

/** What this page knows of a person's encrypted channels: their marks,
 * read once and then told of each new one, to answer "encrypted" at once;
 * a channel not among them is asked of the marks themselves. */
interface Known {
  marks: Marks;
  channels: Set<string>;
  tabs: BroadcastChannel | undefined;
}

const known = new Map<string, Promise<Known>>();

/** The same, once read: what a write asks without waiting. */
const loaded = new Map<string, Known>();

/** Who hears of a channel marked by another tab or the crypto worker. */
const listeners = new Set<(channelId: string) => void>();

/** Marks where the browser has no IndexedDB (tests): one set per person,
 * shared as a browser's database is, so a test writes them as another tab
 * would (marksOf). */
const memoryMarks = new Map<string, MemoryMarks>();

/** The person's marks on this browser; none once they forgot this device,
 * whose marks would otherwise be created anew (forgottenDevice). */
export async function marksOf(userId: string): Promise<Marks> {
  if (isForgotten(userId)) throw new Error('this device was forgotten');
  if (typeof indexedDB !== 'undefined') return indexedDbMarks(userId);
  let m = memoryMarks.get(userId);
  if (!m) {
    m = new MemoryMarks();
    memoryMarks.set(userId, m);
  }
  return m;
}

async function load(userId: string): Promise<Known> {
  const channels = new Set<string>();
  // Listening first: a mark set while the marks are read is not missed.
  const tabs =
    typeof BroadcastChannel === 'undefined' ? undefined : new BroadcastChannel(sealedTopic(userId));
  tabs?.addEventListener('message', (event: MessageEvent<string>) => {
    if (channels.has(event.data)) return;
    channels.add(event.data);
    for (const l of listeners) l(event.data);
  });
  try {
    const marks = await marksOf(userId);
    for (const id of await marks.all()) channels.add(id);
    return { marks, channels, tabs };
  } catch (e) {
    tabs?.close();
    throw e;
  }
}

function knownOf(userId: string): Promise<Known> {
  let k = known.get(userId);
  if (!k) {
    const loading = load(userId);
    // A failed read is not kept: the next channel asks again.
    loading.catch(() => {
      if (known.get(userId) === loading) known.delete(userId);
    });
    loading.then(
      (k) => {
        if (known.get(userId) === loading) loaded.set(userId, k);
      },
      () => undefined,
    );
    known.set(userId, loading);
    k = loading;
  }
  return k;
}

/** The channels marked encrypted here, as this page read and heard them;
 * onMarked hears of each one another tab or the crypto worker marks, so a
 * channel this page holds as plain is read again. */
export async function openSealed(
  userId: string,
  onMarked: (channelId: string) => void,
): Promise<ReadonlySet<string>> {
  listeners.add(onMarked);
  return (await knownOf(userId)).channels;
}

/** Whether userId's channel is marked encrypted on this browser: at once
 * when this page knows it, else confirmed with the marks themselves. */
export async function knownSealed(userId: string, channelId: string): Promise<boolean> {
  const k = await knownOf(userId);
  if (k.channels.has(channelId)) return true;
  if (!(await k.marks.has(channelId))) return false;
  k.channels.add(channelId);
  return true;
}

/** Whether userId had an encrypted channel on this browser: a mark stays
 * after they left it. */
export async function hadSealed(userId: string): Promise<boolean> {
  return (await knownOf(userId)).channels.size > 0;
}

/** Whether userId's channel is marked here, from memory at once, so a
 * write waits for nothing; undefined until the marks are read. */
export function sealedNow(userId: string, channelId: string): boolean | undefined {
  return loaded.get(userId)?.channels.has(channelId);
}

/** Marks userId's channel encrypted for good: the server called it so. */
export async function markSealed(userId: string, channelId: string): Promise<void> {
  const k = await knownOf(userId);
  // Each channel this page knows is marked: by this page, the tab or
  // worker that told it, or the marks it read.
  if (k.channels.has(channelId)) return;
  await k.marks.add(channelId);
  k.channels.add(channelId);
}

/** Forgets what the page read and closes what it opened: signing out, and
 * each test. */
export function resetSealedChannels() {
  for (const k of known.values())
    k.then((x) => {
      x.tabs?.close();
      x.marks.close();
    }).catch(() => undefined);
  known.clear();
  loaded.clear();
  memoryMarks.clear();
  listeners.clear();
}

onForgetAccount(resetSealedChannels);
