// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Dictation's part of the mock server: its settings and the transcription.
import { dictationHandlers, resetDictationMock } from './dictation';

export const handlers = dictationHandlers;

/** Resets the state after each test. */
export function reset() {
  resetDictationMock();
}
