// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

/** Whether a key press belongs to the input method that composes a word
 * (Japanese, Chinese). Safari ends the composition before it reports the
 * Enter that confirmed the word: `isComposing` is false by then, and only
 * the key code 229, which no real key has, tells it apart. */
export const composing = (event: KeyboardEvent): boolean =>
  // eslint-disable-next-line @typescript-eslint/no-deprecated -- the one sign Safari gives
  event.isComposing || event.keyCode === 229;
