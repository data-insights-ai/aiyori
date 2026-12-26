// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Content } from '../payload';

/** A message's content of only text. */
export const text = (t: string): Content => ({ text: t, files: [] });

/** A passkey's PRF answer, made up. */
export const prfOf = () => ({
  credentialId: crypto.getRandomValues(new Uint8Array(16)),
  salt: crypto.getRandomValues(new Uint8Array(32)),
  output: crypto.getRandomValues(new Uint8Array(32)),
});
