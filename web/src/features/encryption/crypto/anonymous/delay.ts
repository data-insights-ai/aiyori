// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// When a ballot goes to the server: not as the member votes, which would
// tell whose it is, but after a wait nobody else knows (docs/reference/
// anonymous-ballots.md, "Timing").

const minute = 60_000;

/** A number from 0 up to 1, of the system's randomness: Math.random's is
 * predictable from earlier ones. */
const chance = () => (crypto.getRandomValues(new Uint32Array(1))[0] ?? 0) / 2 ** 32;

/** When to send a ballot of a poll that closes at closesAt: evenly
 * between a minute and an hour from now, in a poll about to close between
 * an eighth and half of what is left. */
export function sendAt(now: number, closesAt: number): number {
  const left = Math.max(0, closesAt - now);
  const from = Math.min(minute, left / 8);
  const to = Math.min(60 * minute, left / 2);
  return Math.round(now + from + chance() * (to - from));
}
