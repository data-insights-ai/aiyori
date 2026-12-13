// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// People, as identity/people on the server: what the sub-features share, a
// person's profile queries and keys.
export {
  avatarUrl,
  maxAvatarSize,
  profileKeys,
  useProfile,
  useRemoveAvatar,
  useSetAvatar,
  useUpdateUserProfile,
  useSharedChannels,
  useUpdateProfile,
} from './queries';
export type { AvatarSize, Profile, ProfileChange } from './queries';
export { deviceTimeZone, useTimeZone } from './timeZone';
export { useDate } from './useDate';
