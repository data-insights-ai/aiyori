// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A device the person forgot stays forgotten until they are signed in
// again: the page still holds who was signed in until the sign-out
// returns, and a tab whose store vanished takes the next engine at once,
// either of which would open the person's databases anew. localStorage is
// shared by every tab of the browser, so each tab reads the mark before it
// opens one, and closes what it holds when the mark appears (watchForgotten).
// While the sign-out runs the mark says so, and no tab's word from the
// server that the person is signed in takes it back: the session has not
// ended yet.

/** The key of the mark: whose device was forgotten, and when. Signing out
 * keeps it (personalStorage's device choices). */
const forgottenKey = 'aiyori.forgottenDevice';

interface Mark {
  userId: string;
  /** Date.now() as it was set, on this browser's clock. */
  at: number;
  /** The sign-out that forgot the device still runs. */
  signingOut: boolean;
}

// A sign-out takes seconds; one marked running for longer ended with its
// tab (closed meanwhile), and the mark stands as a finished one.
const signOutRuns = 60_000;

// This tab's mark, where localStorage could not take it (blocked, full).
let here: Mark | undefined;

function read(): Mark | undefined {
  if (here) return here;
  try {
    const raw = localStorage.getItem(forgottenKey);
    const mark = raw === null ? undefined : (JSON.parse(raw) as Partial<Mark>);
    if (typeof mark?.userId === 'string' && typeof mark.at === 'number')
      return { userId: mark.userId, at: mark.at, signingOut: mark.signingOut === true };
  } catch {
    // Storage blocked or the mark unreadable: nothing was marked there.
  }
  return undefined;
}

function write(mark: Mark) {
  try {
    localStorage.setItem(forgottenKey, JSON.stringify(mark));
    here = undefined;
  } catch {
    // Storage blocked or full: at least this tab refuses.
    here = mark;
  }
}

/** Marks userId's device forgotten as their sign-out starts, before its
 * databases are deleted. */
export function markForgotten(userId: string, now = Date.now()) {
  write({ userId, at: now, signingOut: true });
}

/** The sign-out that forgot userId's device is done: the mark stays until
 * someone signs in, and an answer of the server fetched after now, that
 * they are signed in, may take it back (seenSignedIn). */
export function signedOutOf(userId: string, now = Date.now()) {
  if (read()?.userId === userId) write({ userId, at: now, signingOut: false });
}

/** Calls onMark with the user whose device another tab forgot, as that
 * tab marks it, so this tab closes what it holds of their databases (an
 * open one would hold up their deletion). */
export function watchForgotten(onMark: (userId: string) => void): () => void {
  const listener = (event: StorageEvent) => {
    if (event.key !== forgottenKey) return;
    const userId = forgottenUser();
    if (userId !== undefined) onMark(userId);
  };
  window.addEventListener('storage', listener);
  return () => {
    window.removeEventListener('storage', listener);
  };
}

/** Whose device was forgotten on this browser since the last sign-in.
 * Another tab may have signed in and removed the mark meanwhile. */
export function forgottenUser(): string | undefined {
  return read()?.userId;
}

/** Whether userId's databases must not be opened again. */
export const isForgotten = (userId: string) => forgottenUser() === userId;

/** Someone is signed in again: their device may be set up anew. */
export function clearForgotten() {
  here = undefined;
  try {
    localStorage.removeItem(forgottenKey);
  } catch {
    // Storage blocked: there is nothing to remove.
  }
}

/** The server said userId is signed in, in an answer fetched at `at`
 * (the query's dataUpdatedAt, on this browser's clock). An answer fetched
 * after the device was forgotten is a session that outlived it: a sign-in
 * that left the page (a sign-on returns on a new page load), or a
 * sign-out that failed. Either way the person is signed in and may set
 * up the device again. A page that still shows what it fetched before
 * keeps refusing. Whether it let the device be set up again. */
export function seenSignedIn(userId: string, at: number): boolean {
  const mark = read();
  if (mark?.userId !== userId || at < mark.at) return false;
  if (mark.signingOut && Date.now() - mark.at < signOutRuns) return false;
  clearForgotten();
  return true;
}
