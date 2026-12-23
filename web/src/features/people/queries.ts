// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api, rawBody } from '../../api/client';
import { fail, ProblemError } from '../../api/problem';
import type { components } from '../../api/schema.gen';
import { quietChange } from '../../ui/failedChanges';
import { identityKeys } from '../identity';

export type Profile = components['schemas']['Profile'];
export type ProfileChange = components['schemas']['ProfileChange'];
type UserProfileChange = components['schemas']['UserProfileChange'];

/** The sizes the server stores an avatar in (identity.AvatarSizes). */
export type AvatarSize = 32 | 64 | 256;

/** The server's limit (identity.MaxAvatarSize); larger images are refused here already. */
export const maxAvatarSize = 5 * 1024 * 1024;

// The event profile.updated (the feature's realtime.ts) invalidates these.
export const profileKeys = {
  all: ['profiles'] as const,
  profile: (id: string) => ['profiles', id] as const,
  /** Its directory entry (`entries.ts`), under the profile so the event
   * refreshes both. */
  entry: (id: string) => ['profiles', id, 'entry'] as const,
  shared: (id: string) => ['profiles', id, 'shared-channels'] as const,
};

/** Where an avatar is; naming its version lets the browser keep it for good. */
export function avatarUrl(userId: string, version: string, size: AvatarSize): string {
  return `/api/v1/users/${userId}/avatar?size=${String(size)}&v=${encodeURIComponent(version)}`;
}

/** A person's profile; nothing is asked for an empty id (no one signed in yet). */
export function useProfile(userId: string) {
  return useQuery({
    queryKey: profileKeys.profile(userId),
    enabled: userId !== '',
    queryFn: async () => {
      const { data, error, response } = await api.GET('/users/{userId}/profile', {
        params: { path: { userId } },
      });
      if (error) fail(error, response);
      return data;
    },
  });
}

/** The channels the caller and this person are both in. */
export function useSharedChannels(userId: string) {
  return useQuery({
    queryKey: profileKeys.shared(userId),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/users/{userId}/shared-channels', {
        params: { path: { userId }, query: { limit: 200 } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** A change to one's own profile refreshes it, the directory and the
 * signed-in person (the name in the sidebar). */
function useProfileMutation<T>(fn: (input: T) => Promise<unknown>, meta?: typeof quietChange) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: fn,
    ...(meta && { meta }),
    onSuccess: () =>
      Promise.all([
        queryClient.invalidateQueries({ queryKey: profileKeys.all }),
        queryClient.invalidateQueries({ queryKey: identityKeys.all }),
      ]),
  });
}

/** Changes one's own profile; with quietChange for a change the app makes
 * by itself. */
export function useUpdateProfile(meta?: typeof quietChange) {
  return useProfileMutation(async (body: ProfileChange) => {
    const { data, error, response } = await api.PATCH('/me/profile', { body });
    if (error) fail(error, response);
    return data;
  }, meta);
}

/** An admin changes a person's name or title (updateUserProfile). */
export function useUpdateUserProfile() {
  return useProfileMutation(
    async ({ userId, body }: { userId: string; body: UserProfileChange }) => {
      const { data, error, response } = await api.PATCH('/users/{userId}/profile', {
        params: { path: { userId } },
        body,
      });
      if (error) fail(error, response);
      return data;
    },
  );
}

export function useSetAvatar() {
  return useProfileMutation(async (file: File) => {
    if (file.size > maxAvatarSize) throw new ProblemError(413, 'Content Too Large');
    const { data, error, response } = await api.PUT('/me/avatar', {
      ...rawBody(file),
    });
    if (error) fail(error, response);
    return data;
  });
}

export function useRemoveAvatar() {
  return useProfileMutation(async () => {
    const { error, response } = await api.DELETE('/me/avatar');
    if (error) fail(error, response);
  });
}
