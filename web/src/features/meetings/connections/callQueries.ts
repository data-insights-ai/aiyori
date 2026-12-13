// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { plainOnly } from '../../chat';

type MeetingCallRequest = components['schemas']['MeetingCallRequest'];

/** Starts a call in the caller's name and posts its card; 409 when they
 * must connect a Google account first (Settings → Connectors). */
export function useCreateMeetingCall(channelId: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (body: MeetingCallRequest) => {
      // The card holds the title the server reads: only in a plain channel.
      await plainOnly(client, channelId);
      const { data, error, response } = await api.POST('/channels/{channelId}/meeting-calls', {
        params: { path: { channelId } },
        body,
      });
      if (error) fail(error, response);
      return data;
    },
  });
}
