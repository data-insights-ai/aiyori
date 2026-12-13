// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { meetingKeys } from '../meetingQueries';

export type CallSettings = components['schemas']['MeetingCallSettings'];
type CallSettingsRequest = components['schemas']['MeetingCallSettingsRequest'];

/** Under the apps' key, which meeting_apps.changed makes stale. */
const settingsKey = [...meetingKeys.apps, 'call-settings', 'google'] as const;

/** Where Google Meet's events come in, for an admin. */
export function useGoogleMeetSettings() {
  return useQuery({
    queryKey: settingsKey,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/meeting-call-settings/{tool}', {
        params: { path: { tool: 'google' } },
      });
      if (error) fail(error, response);
      return data;
    },
  });
}

/** Sets the Pub/Sub topic and its push account, or clears both. */
export function useSetGoogleMeetSettings() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: CallSettingsRequest) => {
      const { data, error, response } = await api.PUT('/meeting-call-settings/{tool}', {
        params: { path: { tool: 'google' } },
        body,
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: meetingKeys.apps }),
  });
}
