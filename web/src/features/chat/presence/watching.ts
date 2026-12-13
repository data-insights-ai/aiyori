// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The people this page shows, whose presence, status and do not disturb
// it watches (ADR 0032): each component that shows a person names them
// while it is mounted, and the page names the most recently shown, at
// most maxWatched, to the server for its realtime connection.

/** How many people the page names at most, the server's limit. */
export const maxWatched = 200;

/** How many mounted components show each person. */
const shownBy = new Map<string, number>();
/** When each shown person was last named, by a count: the newest first. */
const namedAt = new Map<string, number>();
let names = 0;

/** What the server was last told: by which connection, whom. */
let told: { connection: string | undefined; people: Set<string> } = {
  connection: undefined,
  people: new Set(),
};
/** The page's realtime connection, once it opened. */
let connection: string | undefined;

/** Counts one component more that shows the person. */
export function show(userId: string) {
  shownBy.set(userId, (shownBy.get(userId) ?? 0) + 1);
  namedAt.set(userId, ++names);
}

/** Counts one component fewer; a person nobody shows is no longer named. */
export function hide(userId: string) {
  const left = (shownBy.get(userId) ?? 0) - 1;
  if (left > 0) {
    shownBy.set(userId, left);
    return;
  }
  shownBy.delete(userId);
  namedAt.delete(userId);
}

/** The people to name: those shown most recently, at most maxWatched,
 * sorted so the same list asks the same. */
export function watchedPeople(): string[] {
  return [...namedAt.entries()]
    .sort((a, b) => b[1] - a[1])
    .slice(0, maxWatched)
    .map(([id]) => id)
    .sort();
}

/** Whether the server should be told again: another connection, or
 * someone shown it was not told of. Someone no longer shown costs
 * nothing until the next time, so scrolling away asks nothing. */
export function stale(): boolean {
  if (told.connection !== connection) return true;
  return watchedPeople().some((id) => !told.people.has(id));
}

/** Notes what is about to be told: the list now, for this connection. */
export function telling(): { connection: string | undefined; people: string[] } {
  const people = watchedPeople();
  told = { connection, people: new Set(people) };
  return { connection, people };
}

/** The page's realtime connection opened (connection.opened): the
 * server knows the new one of nobody. */
export function connected(id: string | undefined) {
  connection = id;
}

/** Forgets everything; tests start clean with it. */
export function resetWatching() {
  shownBy.clear();
  namedAt.clear();
  names = 0;
  told = { connection: undefined, people: new Set() };
  connection = undefined;
}
