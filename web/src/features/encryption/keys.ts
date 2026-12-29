// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

/** The query keys of end-to-end encryption: the person's keys and devices,
 * the welcomes waiting for this device, and each encrypted channel's group,
 * which the worker brings in step when it refetches. */
export const encryptionKeys = {
  all: ['encryption'] as const,
  keys: ['encryption', 'keys'] as const,
  devices: ['encryption', 'devices'] as const,
  welcomes: ['encryption', 'welcomes'] as const,
  status: ['encryption', 'status'] as const,
  opened: (channelId: string, messageId: string) =>
    ['encryption', 'opened', channelId, messageId] as const,
  openedIn: (channelId: string) => ['encryption', 'opened', channelId] as const,
  allOpened: ['encryption', 'opened'] as const,
  anonymousVotes: ['encryption', 'anonymousVote'] as const,
  anonymousVote: (pollId: string) => ['encryption', 'anonymousVote', pollId] as const,
  anonymousPollCode: (pollId: string) => ['encryption', 'anonymousPollCode', pollId] as const,
  hadSealed: (userId: string) => ['encryption', 'hadSealed', userId] as const,
  groups: ['encryption', 'group'] as const,
  group: (channelId: string) => ['encryption', 'group', channelId] as const,
};
