// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Seals an entry and hands it to the server, anew where the channel's group
// moved to another epoch in between: the server takes one of the current
// epoch alone.
import { ProblemError, problemType } from '../../../api/problem';
import type { EngineOps, EntryKind, Place } from '../../encryption';
import { schemaNumber } from '../schemaNumber';
import type { SealedServer, StoredEntry } from './server';

export const problem = (name: string) => new ProblemError(409, name, undefined, problemType(name));
export const isProblem = (e: unknown, name: string) => e instanceof ProblemError && e.is(name);

/** Whether a place in the group's life comes before another. */
export const older = (a: Place, b: Place) => a.g < b.g || (a.g === b.g && a.e < b.e);

/** Where an entry goes: what it is made on and follows. */
export interface Position {
  version: number;
  previous: string;
  others: string[];
  /** The text a settling chooses, or the snapshot an objection is to. */
  names?: string;
  /** That snapshot's version. */
  against?: number;
}

/** The most further ends an entry names. */
const maxOthers = 64;

/** The further ends beside the one right before. */
export const apart = (hashes: readonly string[], previous: string) =>
  [...new Set(hashes)].filter((h) => h !== '' && h !== previous).slice(0, maxOthers);

const attempts = 4;

export class Writer {
  constructor(
    private readonly p: {
      channelId: string;
      documentId: string;
      engine: Pick<EngineOps, 'sealEntry'>;
      server: SealedServer;
    },
  ) {}

  /** Seals and sends an entry; fits says whether it may go in the epoch it
   * was sealed in. */
  async write(
    kind: EntryKind,
    plain: string,
    at: Position,
    { ref = crypto.randomUUID(), fits }: { ref?: string; fits?: (at: Place) => boolean } = {},
  ): Promise<StoredEntry | undefined> {
    const { engine, server, channelId, documentId } = this.p;
    const { version, previous, others, names } = at;
    const head = { kind, documentId, version, ref, schema: schemaNumber, previous, others, names };
    for (let i = 1; ; i++) {
      const entry = await engine.sealEntry(channelId, head, plain);
      if (fits && !fits(entry.at)) return undefined;
      try {
        return await server.send({
          kind,
          version: at.against ?? version,
          ref,
          schema: schemaNumber,
          sealed: entry.sealed,
          epoch: entry.at.e,
        });
      } catch (e) {
        if (!isProblem(e, 'stale-epoch') || i === attempts) throw e;
      }
    }
  }
}
