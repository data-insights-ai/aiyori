// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The page someone opened before they were signed in (a link to a
// message, an MCP client's consent page, docs/explanation/mcp-oauth.md)
// is where sign-in goes on to. It stays in this tab's storage, so it
// also outlasts a sign-on at a provider. A page someone was signed out of
// is theirs alone: another person who signs in next starts at home.

const key = 'aiyori.afterSignIn';
/** Whose page it is, while someone was signed in on it. */
const ownerKey = 'aiyori.afterSignInOf';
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
  return !signsIn(url.pathname) && !/^\/api(\/|$)/.test(url.pathname);
}

/** The pages that sign in themselves. */
const signsIn = (path: string) => /^\/(sign-in|join)([/?]|$)/.test(path);

// Signed out on purpose: the next sign-in, which may be someone else's,
// starts at home.
let left = false;

/** Keeps path (with its query) for after sign-in; for `userId` alone,
 * whose session ended on it. A page that signs in leaves the one kept: the
 * person is on the way there already. */
export function rememberAfterSignIn(path: string, userId?: string) {
  if (signsIn(path)) return;
  sessionStorage.removeItem(key);
  sessionStorage.removeItem(ownerKey);
  if (left || path === '/' || !isOwn(path)) return;
  sessionStorage.setItem(key, path);
  if (userId !== undefined) sessionStorage.setItem(ownerKey, userId);
}

/** Where to go once `userId` signed in (undefined: before anyone did): the
 * kept page, or home. It stays kept
 * until a page opened (forgetAfterSignIn), so a render twice over goes
 * to the same place. */
export function afterSignIn(userId?: string): string {
  const path = sessionStorage.getItem(key);
  const owner = sessionStorage.getItem(ownerKey);
  const others = userId !== undefined && owner !== null && owner !== userId;
  return path !== null && !others && isOwn(path) ? path : '/';
}

/** A signed-in page opened: the next sign-in goes home again. */
export function forgetAfterSignIn() {
  left = false;
  sessionStorage.removeItem(key);
  sessionStorage.removeItem(ownerKey);
}

/** The person signs out: the page they leave is not kept. */
export function leavingOnPurpose() {
  left = true;
}
