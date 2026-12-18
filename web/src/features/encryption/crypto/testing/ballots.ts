// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Sealed polls' ballots on the server in memory, with the server's rules
// (castSealedBallot): one per voter, replaced only where asked, in the
// group's current epoch and without strays.
import { Conflict } from '../server';

/** A ballot as the server lists it (listSealedBallots). */
export interface ListedBallot {
  userId: string;
  ciphertext: Uint8Array;
}

interface World {
  ballots: Map<string, ListedBallot[]>;
  messages: { id: string; channelId: string }[];
  groups: Map<string, { epoch: number }>;
  strays: (channelId: string) => string[];
}

export function castBallot(
  w: World,
  userId: string,
  pollId: string,
  b: { ciphertext: Uint8Array; epoch: number; replace: boolean },
) {
  const channelId = w.messages.find((m) => m.id === pollId)?.channelId ?? '';
  if (w.groups.get(channelId)?.epoch !== b.epoch || w.strays(channelId).length > 0)
    throw new Conflict('stale epoch');
  const listed = w.ballots.get(pollId) ?? [];
  const earlier = listed.findIndex((x) => x.userId === userId);
  if (earlier >= 0 && !b.replace) throw new Conflict('voted');
  if (earlier >= 0) listed.splice(earlier, 1);
  listed.push({ userId, ciphertext: b.ciphertext });
  w.ballots.set(pollId, listed);
}
