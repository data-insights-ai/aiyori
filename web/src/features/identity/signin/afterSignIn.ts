// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The page someone opened before they were signed in (a link to a
// message, an MCP client's consent page, docs/explanation/mcp-oauth.md)
// is where sign-in goes on to. It stays in this tab's storage, so it
// also outlasts a sign-on at a provider.

const key = 'aiyori.afterSignIn';
// Longer than any address of the app, and than any MCP client's query.
const longest = 5000;

/** Whether path is an address of this app to go on to: never another
 * site's (an open redirect), nor the pages that sign in themselves. */
function isOwn(path: string): boolean {
  if (path.length > longest || !path.startsWith('/')) return false;
  const url = URL.canParse(path, window.location.origin)
    ? new URL(path, window.location.origin)
    : undefined;
  // What the browser reads differently from what is written ("//host",
  // "/\\host", "/a/../b", a line break) is not followed.
  if (url?.origin !== window.location.origin || url.pathname + url.search !== path) return false;
  return !/^\/(sign-in|join|api)(\/|$)/.test(url.pathname);
}

// Signed out on purpose: the next sign-in, which may be someone else's,
// starts at home.
let left = false;

/** Keeps path (with its query) for after sign-in. */
export function rememberAfterSignIn(path: string) {
  if (!left && path !== '/' && isOwn(path)) sessionStorage.setItem(key, path);
  else sessionStorage.removeItem(key);
}

/** Where to go once signed in: the kept page, or home. It stays kept
 * until a page opened (forgetAfterSignIn), so a render twice over goes
 * to the same place. */
export function afterSignIn(): string {
  const path = sessionStorage.getItem(key);
  return path !== null && isOwn(path) ? path : '/';
}

/** A signed-in page opened: the next sign-in goes home again. */
export function forgetAfterSignIn() {
  left = false;
  sessionStorage.removeItem(key);
}

/** The person signs out: the page they leave is not kept. */
export function leavingOnPurpose() {
  left = true;
}
