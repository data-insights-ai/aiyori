// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// What a sealed document's entries did since the page opened it: the
// editor's session reads them as commits, and edits not sent yet are kept
// with the document of the version they are on.
import type { DocumentCommit } from '../queries';
import type { Change } from './chain';
import { type Stood, write } from './kept';

/** How many versions back the document is remembered. */
const remembered = 100;

export class History {
  #changes: Change[] = [];
  readonly #at = new Map<number, Stood>();
  /** The version it starts at. */
  #from: number | undefined;

  stand(stood: Stood) {
    const { version } = stood.held;
    this.#from ??= version;
    this.#at.set(version, stood);
    for (const v of this.#at.keys()) if (v <= version - remembered) this.#at.delete(v);
  }

  add(changes: readonly Change[]) {
    this.#changes.push(...changes);
  }

  clear() {
    this.#changes = [];
    this.#at.clear();
    this.#from = undefined;
  }

  /** The document at a version, as it is kept. */
  at(version: number): unknown {
    const stood = this.#at.get(version);
    return stood && write(stood);
  }

  /** The entries left out for breaking a rule. */
  dropped(): Change[] {
    return this.#changes.filter((c) => c.dropped);
  }

  /** Whether it knows all that came after a version. */
  reaches(version: number): boolean {
    return this.#from !== undefined && version >= this.#from;
  }

  since(version: number): DocumentCommit[] {
    return this.#changes.filter((c) => c.version > version).map(committed);
  }

  made(ref: string): DocumentCommit | undefined {
    const change = this.#changes.find((c) => c.ref === ref);
    return change && committed(change);
  }

  /** Who edited since a version, and how often. */
  editors(version: number): Map<string | undefined, number> {
    const out = new Map<string | undefined, number>();
    for (const c of this.#changes)
      if (c.version > version && c.kind === 'commit' && c.steps.length > 0)
        out.set(c.by, (out.get(c.by) ?? 0) + 1);
    return out;
  }
}

const committed = (c: Change): DocumentCommit => ({
  version: c.version,
  ref: c.ref,
  steps: c.steps.map((s) => s.toJSON() as Record<string, unknown>),
  createdAt: c.at,
});
