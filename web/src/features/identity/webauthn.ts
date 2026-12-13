// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../api/schema.gen';
import { Explained } from '../../api/problem';

type WebAuthnJSON = components['schemas']['WebAuthnJSON'];

/** The person closed the browser's passkey dialog, or it timed out;
 * ErrorText says so by its key. */
export class PasskeyCancelled extends Explained {
  constructor() {
    super('identity.error.cancelled');
  }
}

// The server sends WebAuthn options as JSON and takes the credential back
// as JSON (PublicKeyCredential.toJSON), so no base64 juggling happens here.
async function createPasskey(options: WebAuthnJSON): Promise<WebAuthnJSON> {
  const publicKey = PublicKeyCredential.parseCreationOptionsFromJSON(
    options as unknown as PublicKeyCredentialCreationOptionsJSON,
  );
  return toJSON(await ask(() => navigator.credentials.create({ publicKey })));
}

async function getPasskey(options: WebAuthnJSON): Promise<WebAuthnJSON> {
  const publicKey = PublicKeyCredential.parseRequestOptionsFromJSON(
    options as unknown as PublicKeyCredentialRequestOptionsJSON,
  );
  return toJSON(await ask(() => navigator.credentials.get({ publicKey })));
}

/** The browser's two passkey ceremonies, called through this object so a
 * test can stand in for the browser whatever imported this module first. */
export const ceremonies = { createPasskey, getPasskey };

async function ask(call: () => Promise<Credential | null>): Promise<Credential | null> {
  try {
    return await call();
  } catch (error) {
    // NotAllowedError is what browsers report for both cancel and timeout.
    if (error instanceof DOMException && error.name === 'NotAllowedError')
      throw new PasskeyCancelled();
    throw error;
  }
}

function toJSON(credential: Credential | null): WebAuthnJSON {
  if (!(credential instanceof PublicKeyCredential)) throw new PasskeyCancelled();
  return credential.toJSON() as unknown as WebAuthnJSON;
}

/** The passkey cannot give a PRF output (WebAuthn's prf extension): an
 * older authenticator or browser. */
export class PrfUnsupported extends Error {}

const prfInput = (salt: Uint8Array) => ({ first: new Uint8Array(salt) });

const prfOutput = (c: PublicKeyCredential) => {
  const first = c.getClientExtensionResults().prf?.results?.first;
  return first === undefined
    ? undefined
    : new Uint8Array(first instanceof ArrayBuffer ? first : first.buffer);
};

const base64url = (b: Uint8Array) =>
  btoa(String.fromCharCode(...b))
    .replace(/\+/g, '-')
    .replace(/\//g, '_')
    .replace(/=+$/, '');

/** Evaluates the PRF of one of the passkeys, each with its own input; it
 * answers which passkey and its output. */
async function evaluatePrf(passkeys: { credentialId: Uint8Array; salt: Uint8Array }[]) {
  const credential = await ask(() =>
    navigator.credentials.get({
      publicKey: {
        challenge: crypto.getRandomValues(new Uint8Array(32)),
        allowCredentials: passkeys.map((p) => ({
          type: 'public-key',
          id: new Uint8Array(p.credentialId),
        })),
        userVerification: 'required',
        extensions: {
          prf: {
            evalByCredential: Object.fromEntries(
              passkeys.map((p) => [base64url(p.credentialId), prfInput(p.salt)]),
            ),
          },
        },
      },
    }),
  );
  if (!(credential instanceof PublicKeyCredential)) throw new PasskeyCancelled();
  const output = prfOutput(credential);
  if (!output) throw new PrfUnsupported();
  const credentialId = new Uint8Array(credential.rawId);
  const salt = passkeys.find((p) => base64url(p.credentialId) === base64url(credentialId))?.salt;
  if (!salt) throw new PasskeyCancelled();
  return { credentialId, salt, output };
}

/** Makes a passkey that only opens the key backup of end-to-end encrypted
 * channels (ADR 0006), not one to sign in with, and its PRF output for
 * salt. No server checks it: the output itself is what matters. */
async function createPrfPasskey(p: {
  userId: string;
  name: string;
  label: string;
  salt: Uint8Array;
}) {
  const credential = await ask(() =>
    navigator.credentials.create({
      publicKey: {
        rp: { name: p.label },
        user: {
          id: new TextEncoder().encode(`e2ee:${p.userId}`),
          name: p.name,
          displayName: p.label,
        },
        challenge: crypto.getRandomValues(new Uint8Array(32)),
        pubKeyCredParams: [
          { type: 'public-key', alg: -8 },
          { type: 'public-key', alg: -7 },
          { type: 'public-key', alg: -257 },
        ],
        authenticatorSelection: { residentKey: 'preferred', userVerification: 'required' },
        extensions: { prf: { eval: prfInput(p.salt) } },
      },
    }),
  );
  if (!(credential instanceof PublicKeyCredential)) throw new PasskeyCancelled();
  if (credential.getClientExtensionResults().prf?.enabled === false) throw new PrfUnsupported();
  const credentialId = new Uint8Array(credential.rawId);
  // Most authenticators give the output only when asked with the passkey.
  return prfOutput(credential) !== undefined
    ? { credentialId, salt: p.salt, output: prfOutput(credential) as Uint8Array }
    : evaluatePrf([{ credentialId, salt: p.salt }]);
}

/** The PRF ceremonies of the key backup, through this object so a test
 * can stand in for the browser. */
export const prfCeremonies = { createPrfPasskey, evaluatePrf };
