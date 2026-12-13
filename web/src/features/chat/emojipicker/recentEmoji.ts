// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

const key = 'aiyori.recentEmoji';
const kept = 8;

/** The emoji this browser reacted with lately, newest first. A
 * convenience only: storage may be missing or blocked, and then the list
 * is empty. */
export function recentEmoji(): string[] {
  try {
    const raw: unknown = JSON.parse(localStorage.getItem(key) ?? '[]');
    return Array.isArray(raw) ? raw.filter((e): e is string => typeof e === 'string') : [];
  } catch {
    return [];
  }
}

/** Puts an emoji first in the recent list. */
export function rememberEmoji(emoji: string) {
  const next = [emoji, ...recentEmoji().filter((e) => e !== emoji)].slice(0, kept);
  try {
    localStorage.setItem(key, JSON.stringify(next));
  } catch {
    // Without storage there is no recent list; reacting still works.
  }
}
