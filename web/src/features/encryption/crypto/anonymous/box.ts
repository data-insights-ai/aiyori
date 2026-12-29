// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// An anonymous ballot as it stands in the box: the choice sealed under the
// poll's secret and signed by the voter's key of this poll
// alone, with the token that key was given. It names nobody and says
// nothing of when, and every one is as long as any other.
import { fromBase64 } from '../bytes';
import { isSealedBy, openUnder, sealUnder } from '../mls';
import type { AnonymousBallot } from '../server';

/** The length of every ballot's plaintext: the longest choice of a poll's
 * 20 options fits. */
const plainLength = 256;

interface Where {
  channelId: string;
  pollId: string;
  /** The digest of the poll the ballot is for, as its voter was shown it:
   * one of another poll under the same id does not open here. */
  digest: string;
  /** The poll's secret. */
  secret: Uint8Array;
}

const place = (
  { channelId, pollId, digest }: Omit<Where, 'secret'>,
  b: Pick<AnonymousBallot, 'key' | 'revision'>,
) => `aiyori anonymous ballot\n${channelId}\n${pollId}\n${digest}\n${b.key}\n${String(b.revision)}`;

/** Seals a choice as the holder of a token. */
export async function seal(
  w: Where,
  holder: { key: string; signKey: Uint8Array; randomizer: string; token: string },
  revision: number,
  choice: readonly string[],
): Promise<AnonymousBallot> {
  const sorted = [...choice].sort((a, b) => Number(a) - Number(b));
  const text = JSON.stringify({ v: 1, kind: 'anonymousBallot', choice: sorted });
  if (text.length > plainLength) throw new Error('a choice longer than a ballot');
  const { key, randomizer, token } = holder;
  const bound = place(w, { key, revision });
  const plain = new TextEncoder().encode(text.padEnd(plainLength));
  const { n, c, s } = await sealUnder(w.secret, holder.signKey, bound, plain);
  return { key, randomizer, token, revision, nonce: n, ciphertext: c, signature: s };
}

/** Whether the ballot's own key signed it for this poll. */
export const isSigned = (w: Omit<Where, 'secret'>, b: AnonymousBallot) =>
  isSealedBy(fromBase64(b.key), place(w, b), {
    n: b.nonce,
    c: b.ciphertext,
    s: b.signature,
  });

/** The choice sealed in a ballot; undefined for one that does not open or
 * holds none. */
export async function choiceOf(w: Where, b: AnonymousBallot): Promise<string[] | undefined> {
  const bound = place(w, b);
  const plain = await openUnder(w.secret, bound, { n: b.nonce, c: b.ciphertext, s: b.signature });
  try {
    const p = JSON.parse(new TextDecoder().decode(plain)) as {
      v?: unknown;
      kind?: unknown;
      choice?: unknown;
    };
    const { choice } = p;
    const ok =
      p.v === 1 &&
      p.kind === 'anonymousBallot' &&
      Array.isArray(choice) &&
      choice.every((x) => typeof x === 'string');
    return ok ? choice : undefined;
  } catch {
    return undefined;
  }
}
