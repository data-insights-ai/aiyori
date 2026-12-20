// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Notifications' shared base: their queries and keys and how one reads.
export { placeOf, useConversationName, useDescribe } from './describe';
export {
  notifyKeys,
  useAppearOffline,
  useChannelSettings,
  useDoNotDisturb,
  useInbox,
  useNotificationSettings,
  useNotifications,
  useSettingsMutation,
  useUpdateSettings,
} from './queries';
export { WaitingForYou } from './waiting';
export {
  acceptProposal,
  ProposalRefused,
  rejectProposal,
  useAcceptProposal,
  useDecision,
  useProposal,
  useProposals,
  useRejectProposal,
  waitingKeys,
} from './waiting';
export type { Proposal, ProposalKind } from './waiting';
export type {
  ChannelSettingsUpdate,
  Inbox,
  Level,
  Notification,
  NotificationSettings,
  SettingsUpdate,
} from './queries';
