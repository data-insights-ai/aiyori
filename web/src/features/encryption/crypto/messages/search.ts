// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The search over what this device opened: the server cannot read it.
import type { DocumentTexts } from '../documents';
import { type Store, getJson } from '../store';

/** A hit of the local search. */
export interface Hit {
  channelId: string;
  messageId: string;
  text: string;
}

/** The most hits a search shows. */
const mostHits = 50;

/** How much of a document's text a hit shows. */
const shown = 200;

/** The messages this device opened that contain every word of q, then those
 * of the sealed documents whose text does. */
export async function search(
  p: { store: Store; texts: DocumentTexts | undefined },
  q: string,
  channelId?: string,
): Promise<Hit[]> {
  const words = q.toLowerCase().split(/\s+/).filter(Boolean);
  if (words.length === 0) return [];
  const all = (text: string) => words.every((w) => text.toLowerCase().includes(w));
  const hits = await messages(p.store, all, channelId);
  if (!p.texts || hits.length >= mostHits) return hits;
  for await (const t of p.texts.texts(channelId)) {
    if (!all(t.words) || hits.some((h) => h.messageId === t.messageId)) continue;
    hits.push({ channelId: t.channelId, messageId: t.messageId, text: t.words.slice(0, shown) });
    if (hits.length >= mostHits) break;
  }
  return hits;
}

async function messages(store: Store, all: (text: string) => boolean, channelId?: string) {
  const hits: Hit[] = [];
  for (const key of await store.keys(channelId ? `msg:${channelId}:` : 'msg:')) {
    const k = await getJson<{ payload?: { text?: string } }>(store, key);
    const text = k?.payload?.text ?? '';
    if (!all(text)) continue;
    const [, ch = '', id = ''] = key.split(':');
    hits.push({ channelId: ch, messageId: id, text });
    if (hits.length >= mostHits) break;
  }
  return hits;
}
