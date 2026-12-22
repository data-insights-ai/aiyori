// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A page that only a signed-in person can answer and that someone else's
// site sent the browser to (an MCP client's consent page, docs/explanation/mcp-oauth.md) is
// where sign-in goes back to; any other page starts at home, as before.

const key = 'aiyori.afterSignIn';
// The authorization endpoint with the client's query, or a request's
// consent page; a query longer than any client sends is not kept.
const kept = /^\/connect(\/[0-9a-f-]{36}|\?[^#]{1,4096})$/;

/** Keeps path (with its query) for after sign-in, when it is a page
 * worth returning to. */
export function rememberAfterSignIn(path: string) {
  if (kept.test(path)) sessionStorage.setItem(key, path);
}

/** Where to go once signed in: the kept page, or home. It stays kept
 * until that page opened (forgetAfterSignIn), so a render twice over
 * goes to the same place. */
export function afterSignIn(): string {
  const path = sessionStorage.getItem(key);
  return path && kept.test(path) ? path : '/';
}

/** The kept page opened: sign-in goes home again. */
export function forgetAfterSignIn() {
  sessionStorage.removeItem(key);
}
