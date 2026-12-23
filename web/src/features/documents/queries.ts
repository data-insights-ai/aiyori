// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// document.changed on the channel's topic makes these stale (realtime.ts);
// an open document hears the event itself and fetches the commits.
export const documentKeys = {
  list: (channelId: string) => ['documents', 'list', channelId] as const,
};
