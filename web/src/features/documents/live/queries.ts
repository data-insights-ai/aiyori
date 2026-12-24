// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useQuery } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import { documentKeys } from '../queries';

/** The kinds of live block and whether the module of each is on, read anew
 * with each document that is opened: no event tells of a switch. */
export function useLiveBlockKinds() {
  return useQuery({
    queryKey: documentKeys.liveBlocks,
    gcTime: 0,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/live-blocks');
      if (error) fail(error, response);
      return data.items;
    },
  });
}
