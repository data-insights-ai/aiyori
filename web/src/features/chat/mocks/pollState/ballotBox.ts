// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { RSABSSA } from '@cloudflare/blindrsa-ts';

import type { components } from '../../../../api/schema.gen';

// The server's side of anonymous sealed polls in the mock (docs/reference/
// anonymous-ballots.md): it signs one token per member without seeing it,
// and keeps the ballots by the key they came with. It checks a ballot's
// token no more than a lying server would: the voters' devices do.

type Schemas = components['schemas'];
type Request = Schemas['BallotTokenHolder'];
type Ballot = Schemas['AnonymousBallot'];

const suite = RSABSSA.SHA384.PSS.Randomized();
const bytes = (s: string) => Uint8Array.from(atob(s), (c) => c.charCodeAt(0));
const text = (b: Uint8Array) => btoa(String.fromCharCode(...b));

const numberOf = (b: Uint8Array) =>
  BigInt('0x' + Array.from(b, (x) => x.toString(16).padStart(2, '0')).join(''));

const fromUrl = (s = '') => bytes(s.replaceAll('-', '+').replaceAll('_', '/'));

/** RSA's private operation as the mock server does it (the library's takes
 * a second in a browser, which has none to offer). No secret of anyone's
 * hangs on it; Aiyori's server signs with circl. */
async function signRaw(key: CryptoKey, blinded: Uint8Array) {
  const jwk = await crypto.subtle.exportKey('jwk', key);
  const n = numberOf(fromUrl(jwk.n));
  let base = numberOf(blinded);
  let out = 1n;
  for (let d = numberOf(fromUrl(jwk.d)); d > 0n; d >>= 1n) {
    if (d & 1n) out = (out * base) % n;
    base = (base * base) % n;
  }
  const hex = out.toString(16).padStart(blinded.length * 2, '0');
  return Uint8Array.from(hex.match(/../g) ?? [], (x) => parseInt(x, 16));
}

/** A poll's signing key as createBallotKey makes it. */
export async function newBallotKey() {
  const pair = await suite.generateKey({
    modulusLength: 3072,
    publicExponent: new Uint8Array([1, 0, 1]),
  });
  const spki = new Uint8Array(await crypto.subtle.exportKey('spki', pair.publicKey));
  return { id: crypto.randomUUID(), publicKey: text(spki), privateKey: pair.privateKey };
}

export type SigningKey = Awaited<ReturnType<typeof newBallotKey>>;

export class BallotBox {
  readonly requests: Request[] = [];
  readonly ballots: Ballot[] = [];
  /** Requests gone with their account, as the server says. */
  erased = 0;

  constructor(private readonly key: SigningKey) {}

  /** Signs a blinded message, whoever asks for it. */
  async sign(blinded: string) {
    return text(await signRaw(this.key.privateKey, bytes(blinded)));
  }

  /** Notes who asks and signs; undefined for a member's second request
   * that asks for another token. */
  async issue(request: Request): Promise<string | undefined> {
    const earlier = this.requests.find((r) => r.userId === request.userId);
    if (earlier && earlier.blinded !== request.blinded) return undefined;
    if (!earlier) this.requests.push(request);
    return this.sign(request.blinded);
  }

  /** Takes a ballot, or a later revision of one; false for an earlier. */
  cast(ballot: Ballot): boolean {
    const at = this.ballots.findIndex((b) => b.key === ballot.key);
    const earlier = this.ballots[at];
    if (earlier && earlier.revision >= ballot.revision)
      return JSON.stringify(earlier) === JSON.stringify(ballot);
    if (earlier) this.ballots[at] = ballot;
    else this.ballots.push(ballot);
    return true;
  }
}
