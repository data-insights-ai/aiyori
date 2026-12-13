// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Groups' part of the mock server, with the channels' linked groups.
import { channelGroupHandlers, resetChannelGroupsMock } from './channelGroups';
import { groupHandlers, resetGroupsMock } from './groups';

export const handlers = [...groupHandlers, ...channelGroupHandlers];

/** Resets the state after each test. */
export function reset() {
  resetGroupsMock();
  resetChannelGroupsMock();
}
