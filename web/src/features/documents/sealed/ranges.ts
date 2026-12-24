// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Where the comments of a sealed document stand: a comment's reply seals
// the version and the words it was written on, and every device moves them
// with each entry it takes, by the rule the server has for a plain document
// (internal/engine/ranges.go). A snapshot carries them for a device that
// starts from it.
import { type Step, StepMap } from '@tiptap/pm/transform';

import type { Ranges } from './text';

type Range = Ranges[string];

/** How one version moved positions, as it is kept: the numbers of its
 * steps' maps. */
interface Move {
  version: number;
  maps: number[][];
}

/** How many versions back a comment's words are still found. */
const kept = 1000;

/** The numbers of a map, which the types leave out. */
const numbers = (m: StepMap) => [...(m as unknown as { ranges: readonly number[] }).ranges];

/** What is typed at an edge stays outside; what is gone stays gone. */
function over([from, to]: Range, m: StepMap): Range {
  if (from >= to) return [m.map(from, 1), m.map(from, 1)];
  const start = m.map(from, 1);
  return [start, Math.max(start, m.map(to, -1))];
}

export class Placed {
  constructor(
    readonly ranges: Ranges = {},
    readonly moves: readonly Move[] = [],
  ) {}

  /** Follows a version's steps. */
  moved(version: number, steps: readonly Step[]): Placed {
    const maps = steps.map((s) => s.getMap());
    const ranges = Object.fromEntries(
      Object.entries(this.ranges).map(([id, r]) => [id, maps.reduce(over, r)]),
    );
    const moves = [...this.moves, { version, maps: maps.map(numbers) }].slice(-kept);
    return new Placed(ranges, moves);
  }

  /** Takes in a comment written on a version; one it knows stays. It is
   * left without words where the versions since are no longer known. */
  add(id: string, version: number, range: Range, now: number): Placed {
    if (id in this.ranges) return this;
    const since = this.moves.filter((m) => m.version > version);
    if (version > now || since.length !== now - version) return this;
    const maps = since.flatMap((m) => m.maps.map((n) => new StepMap(n)));
    return new Placed({ ...this.ranges, [id]: maps.reduce(over, range) }, this.moves);
  }
}
