// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// The mocks keep their state in the page's memory, so a step that leaves
// the page (a sign-on at a provider, a connector's sign-in at its
// authorization server) starts the next load from the seed. What the
// server would still know then, such as the session, crosses to that load
// through sessionStorage here. Each entry is read once.

const prefix = 'aiyori.mock.';

/** Leaves a value for the next page load. */
export function handOver(key: string, value: unknown) {
  try {
    sessionStorage.setItem(prefix + key, JSON.stringify(value));
  } catch {
    // Without storage the next load starts from the seed, as a fresh mock does.
  }
}

/** Takes what the last page left under the key; undefined without it. */
export function takeHandover(key: string): unknown {
  try {
    const raw = sessionStorage.getItem(prefix + key);
    sessionStorage.removeItem(prefix + key);
    return raw ? JSON.parse(raw) : undefined;
  } catch {
    return undefined;
  }
}

/** The session the next load starts with: signed in, and linked to a
 * sign-on provider when a link was made. The identity mock reads it. */
export interface SessionHandover {
  signedIn: boolean;
  link?: string;
}

export const sessionKey = 'session';
