// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

/** What the browser keeps of this device's choices, not of the person,
 * which stays after signing out (docs/explanation/security.md, On a
 * person's device): the thread panel's width, a hint dismissed on this
 * device, the measurements' switch. */
const deviceChoices = new Set([
  'aiyori.threadWidth',
  'aiyori.homeScreenHint',
  'aiyori.pushHint',
  'aiyori.screenMeasurements',
  // Whose device was forgotten, until the next sign-in (encryption's
  // forgottenDevice): its databases must not be opened again meanwhile.
  'aiyori.forgottenDevice',
]);

/** Removes the person's entries of the app from localStorage as they sign
 * out or their session ends: every `aiyori.*` key but the device's
 * choices, so the next person on this browser finds none of the last
 * one's emoji, picker or time zone answer. A key a feature adds later is
 * the person's unless it joins deviceChoices. sessionStorage lives as long
 * as the tab and holds nothing of the person; the end-to-end encryption
 * stores in IndexedDB stay unless the person signs out and forgets the
 * device (useSignOut, security.md). */
export function forgetPersonalStorage(storage: Storage | undefined = localStorageOrNone()) {
  if (!storage) return;
  const keys = Array.from({ length: storage.length }, (_, i) => storage.key(i));
  for (const key of keys)
    if (key?.startsWith('aiyori.') && !deviceChoices.has(key)) storage.removeItem(key);
}

/** Removes the entries that name a person, once another one is found
 * signed in: the rest is the next person's by then. */
export function forgetEntriesOf(
  person: string,
  storage: Storage | undefined = localStorageOrNone(),
) {
  if (!storage) return;
  const keys = Array.from({ length: storage.length }, (_, i) => storage.key(i));
  for (const key of keys)
    if (key?.startsWith('aiyori.') && key.includes(`.${person}`) && !deviceChoices.has(key))
      storage.removeItem(key);
}

function localStorageOrNone(): Storage | undefined {
  try {
    return localStorage;
  } catch {
    // Storage blocked: there is nothing to forget.
    return undefined;
  }
}
