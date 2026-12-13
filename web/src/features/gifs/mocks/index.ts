// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// GIFs' part of the mock server: the search, its settings and the images.
import { gifHandlers, resetGifMock } from './gifs';

export const handlers = gifHandlers;

/** Resets the state after each test. */
export function reset() {
  resetGifMock();
}
