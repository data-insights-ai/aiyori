// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A sealed document as this device keeps it between visits, in the crypto
// worker's sealed store.
import { documentSchema } from '../schema';
import type { Held, SnapshotTaken, Stop } from './chain';
import { Placed } from './ranges';
import { hashOf, readRanges } from './text';

/** A document as this device stands with it. */
export interface Stood {
  held: Held;
  placed: Placed;
  /** This device stopped here and sealed its own text for the others to
   * compare: said until the person has read it. */
  split?: Stop | undefined;
}

interface Written {
  version: number;
  hash: string;
  place: Held['place'];
  title: string;
  doc: unknown;
  snapshot: SnapshotTaken;
  ranges: Placed['ranges'];
  moves: Placed['moves'];
  split?: Stop | undefined;
}

export const write = ({ held, placed, split }: Stood): Written => ({
  version: held.version,
  hash: held.hash,
  place: held.place,
  title: held.text.title,
  doc: held.text.doc.toJSON() as unknown,
  snapshot: held.snapshot,
  ranges: placed.ranges,
  moves: placed.moves,
  split,
});

/** What was kept; undefined where this release cannot read it. */
export async function read(state: unknown): Promise<Stood | undefined> {
  try {
    const w = state as Written;
    const doc = documentSchema.nodeFromJSON(w.doc);
    doc.check();
    const text = { title: w.title, doc };
    const { version, hash, place, snapshot } = w;
    return {
      held: { version, hash, place, text, base: await hashOf(text), snapshot },
      placed: new Placed(readRanges(w.ranges, doc.content.size), w.moves),
      split: w.split,
    };
  } catch {
    return undefined;
  }
}
