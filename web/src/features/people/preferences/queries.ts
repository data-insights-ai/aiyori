// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useMutationState, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail, nobodySignedIn } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { identityKeys } from '../../identity';

export type Preferences = components['schemas']['Preferences'];
export type PreferencesChange = components['schemas']['PreferencesChange'];

// Under the identity keys, so signing in or out refetches them.
const preferenceKeys = {
  mine: identityKeys.preferences,
  update: [...identityKeys.preferences, 'update'] as const,
};

/** What applies until the server answers, and for nobody signed in. */
export const defaultPreferences: Preferences = {
  theme: 'auto',
  density: 'comfortable',
  language: 'auto',
  timeFormat: 'auto',
  sendKey: 'enter',
  linkPreviews: true,
  unreadSection: false,
  joinLeave: true,
  previewMyLinks: true,
};

/** The signed-in person's preferences; the defaults for nobody signed in. */
export function usePreferences() {
  return useQuery({
    queryKey: preferenceKeys.mine,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/me/preferences');
      if (nobodySignedIn(error, response)) return defaultPreferences;
      if (error) fail(error, response);
      return data;
    },
  });
}

/** The preferences in force: the server's, or the defaults meanwhile. */
export function usePreferenceValues(): Preferences {
  return usePreferences().data ?? defaultPreferences;
}

/** Changes preferences. The change shows at once and is undone if the
 * server refuses it. */
export function useUpdatePreferences() {
  const queryClient = useQueryClient();
  const key = preferenceKeys.mine;
  return useMutation({
    mutationKey: preferenceKeys.update,
    mutationFn: async (change: PreferencesChange) => {
      const { data, error, response } = await api.PATCH('/me/preferences', { body: change });
      if (error) fail(error, response);
      return data;
    },
    onMutate: async (change) => {
      await queryClient.cancelQueries({ queryKey: key });
      const before = queryClient.getQueryData<Preferences>(key);
      queryClient.setQueryData<Preferences>(key, { ...(before ?? defaultPreferences), ...change });
      return { before };
    },
    onError: (_error, _change, context) => {
      queryClient.setQueryData(key, context?.before);
    },
    onSuccess: (prefs) => {
      queryClient.setQueryData(key, prefs);
    },
  });
}

/** The error of the latest change of preferences, wherever on the page it
 * was made; null once a later one succeeds. */
export function useLastPreferencesError(): Error | null {
  const states = useMutationState({
    filters: { mutationKey: preferenceKeys.update },
    select: (m) => m.state.error,
  });
  return states.at(-1) ?? null;
}
