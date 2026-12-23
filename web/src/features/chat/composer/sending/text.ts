// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// What is written in each composer, by its place (composerPlace), kept
// beyond the composer: a message that fails gives its text back also
// when the person has gone on to another conversation.
import { readKept, useKeptState, writeKept } from '../../../../ui/keptState';

const textKey = (place: string) => `text:${place}`;
/** The text failed messages gave back, which stands first in the field. */
const returnedKey = (place: string) => `returned:${place}`;

/** The text written at a place now. */
export const textAt = (place: string) => (readKept(textKey(place)) as string | undefined) ?? '';

export function writeTextAt(place: string, text: string) {
  writeKept(textKey(place), text === '' ? undefined : text);
}

/** The text of the composer at a place. */
export function useKeptText(place: string) {
  const [text = ''] = useKeptState<string>(textKey(place));
  return [
    text,
    (next: string) => {
      writeTextAt(place, next);
    },
  ] as const;
}

/** Gives the text of a message that was not sent back to its place, before
 * what was written since and after what earlier ones gave back, so
 * several come back in the order they were written. */
export function giveTextBack(place: string, text: string) {
  if (text.trim() === '') return;
  const now = textAt(place);
  const before = readKept(returnedKey(place)) as string | undefined;
  const first = before !== undefined && now.startsWith(before) ? before : '';
  const returned = joined([first, text]);
  writeKept(returnedKey(place), returned);
  writeTextAt(place, joined([returned, now.slice(first.length)]));
}

/** Takes a command's text out of its place once it ran, and leaves what
 * was written meanwhile. */
export function removeText(place: string, text: string) {
  const now = textAt(place);
  if (now.startsWith(text)) writeTextAt(place, now.slice(text.length).trimStart());
}

/** Texts one after another, each a paragraph of its own; the last keeps
 * its end, where the person may be writing. */
export function joined(texts: readonly string[]) {
  const parts = texts.filter((t) => t.trim() !== '');
  return parts
    .map((t, i) => {
      const from = i === 0 ? t : t.trimStart();
      return i === parts.length - 1 ? from : from.trimEnd();
    })
    .join('\n\n');
}
