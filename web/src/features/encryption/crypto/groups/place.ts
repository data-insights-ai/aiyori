// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { ClientState } from 'ts-mls';

import * as mls from '../mls';

/** Where a group's epoch is: its generation and its epoch in it. */
export interface Place {
  g: number;
  e: number;
}

/** Whether a comes before b: an earlier generation, or an earlier epoch
 * of the same one. */
export const isBefore = (a: Place, b: Place) => a.g < b.g || (a.g === b.g && a.e < b.e);

/** Where a group's state is. */
export const placeOf = (state: ClientState): Place => ({
  g: mls.groupGeneration(state),
  e: Number(mls.epoch(state)),
});

/** Where a message was sealed. */
export function placeOfMessage(ciphertext: Uint8Array): Place | undefined {
  const group = mls.messageGroup(ciphertext);
  const epoch = mls.epochOf(ciphertext);
  return group && epoch !== undefined ? { g: group.generation, e: Number(epoch) } : undefined;
}
