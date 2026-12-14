// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The pending invitations and sending a mailed one's link again.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import { freshly, identityKeys } from '..';

/** The invitations that can still be accepted, with where each one's mail
 * stands; for admins only. */
export function usePendingInvites(enabled: boolean) {
  return useQuery({
    queryKey: identityKeys.invites,
    enabled,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/invites');
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** Mails a mailed invitation's link again; an admin's or compliance
 * account's asks the person to confirm who they are first. */
export function useResendInviteMail() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (inviteId: string) => {
      const { data, error, response } = await freshly(() =>
        api.POST('/invites/{inviteId}/mail', { params: { path: { inviteId } } }),
      );
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: identityKeys.invites }),
  });
}
