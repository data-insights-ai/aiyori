// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Admitted } from '../crypto';

/** A ballot as the server lists it, with what this device admitted of it
 * (crypto/ballots/admit.ts: every check one ballot passes). */
export interface Listed {
  userId: string;
  /** As the server lists it (base64). */
  ciphertext: string;
  admitted: Admitted;
}

/** What this device counts of a sealed poll's ballots. */
export interface Tally {
  /** Votes by option value. */
  votes: Map<string, number>;
  /** Who chose what, of the ballots counted. */
  counted: { userId: string; choice: string[] }[];
  /** Ballots this device cannot open (sealed before it joined the
   * group, or in an epoch it never held): counted apart, never guessed. */
  unopened: number;
  /** Ballots this device dropped. */
  dropped: number;
}

/**
 * Tallies a sealed poll's listed ballots on this device (docs/explanation/documents-and-polls.md, "Polls,
 * sealed"), across them once each passed admit: one whose ciphertext a
 * counted ballot has already is dropped as a repeat; of two of one voter,
 * which the server lists only once, the one sealed later counts.
 */
export function tally(rows: readonly Listed[]): Tally {
  let unopened = 0;
  let dropped = 0;
  const byVoter = new Map<string, { choice: string[]; at: number; ciphertext: string }>();
  const seen = new Set<string>();
  for (const row of rows) {
    const a = row.admitted;
    if (a.state === 'unopened') {
      unopened++;
      continue;
    }
    if (a.state !== 'counted' || seen.has(row.ciphertext)) {
      dropped++;
      continue;
    }
    const earlier = byVoter.get(row.userId);
    if (earlier) dropped++;
    if (earlier && earlier.at >= a.at) continue;
    seen.add(row.ciphertext);
    byVoter.set(row.userId, { choice: a.choice, at: a.at, ciphertext: row.ciphertext });
  }
  const votes = new Map<string, number>();
  const counted = [...byVoter].map(([userId, b]) => {
    for (const c of b.choice) votes.set(c, (votes.get(c) ?? 0) + 1);
    return { userId, choice: b.choice };
  });
  return { votes, counted, unopened, dropped };
}
