// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Custom emoji's part of the mock server.
import { emojiHandlers, resetEmojiMock } from './emoji';

export const handlers = emojiHandlers;

/** Resets the state after each test. */
export function reset() {
  resetEmojiMock();
}
