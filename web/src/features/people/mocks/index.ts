// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// People's part of the mock server: profiles and preferences.
import { preferenceHandlers, resetPreferencesMock } from './preferences';
import { profileHandlers, resetProfilesMock } from './profiles';

export const handlers = [...profileHandlers, ...preferenceHandlers];

/** Resets the state after each test. */
export function reset() {
  resetProfilesMock();
  resetPreferencesMock();
}
