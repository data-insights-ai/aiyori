// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { toast } from '@data-insights-ai/ui';
import { QueryCache, QueryClient, onlineManager } from '@tanstack/react-query';
import i18next from 'i18next';

import { ProblemError, Unreachable } from '../api/problem';
import { identityKeys } from '../features/identity';
import { unsaidText } from '../ui/ErrorText';
import { onUnsaidFailure } from '../ui/failedChanges';

// Data stays fresh until a realtime message invalidates it
// (docs/explanation/architecture.md, Realtime), so queries do not refetch
// on focus or on a timer.
/** A read that failed runs once more, unless the server refused it (a 4xx):
 * the same request gets the same refusal, and the page says it at once.
 * One that did not reach the server runs up to three times more (after 1,
 * 2 and 4 s): a network that changes or a server that restarts is back
 * within that; later the connection's return runs it (status.ts). Offline
 * it waits instead (networkMode online, TanStack's default). Tests see
 * every failure at once instead of after a retry delay. */
export function retryRead(failures: number, error: Error): boolean {
  if (error instanceof ProblemError && error.status >= 400 && error.status < 500) return false;
  return failures < (error instanceof Unreachable ? 3 : 1);
}

export function createQueryClient(): QueryClient {
  // A start without a connection (the offline shell) waits for it instead
  // of failing; the online event sends the waiting queries.
  onlineManager.setOnline(navigator.onLine);
  const queryClient: QueryClient = new QueryClient({
    // A refusal for want of a session asks who is signed in: nobody, and
    // the page shows sign-in and forgets the account (RequireSignedIn).
    queryCache: new QueryCache({
      onError: (error, query) => {
        if (
          error instanceof ProblemError &&
          error.status === 401 &&
          query.queryKey[0] !== identityKeys.all[0]
        )
          void queryClient.invalidateQueries({ queryKey: identityKeys.me, exact: true });
      },
    }),
    defaultOptions: {
      queries: {
        staleTime: Infinity,
        refetchOnWindowFocus: false,
        retry: import.meta.env.MODE === 'test' ? false : retryRead,
      },
    },
  });
  // A change that failed never does so without a word.
  onUnsaidFailure(queryClient, (error) => {
    const title = unsaidText(error, (key) => i18next.t(key));
    if (title !== undefined) toast({ title });
  });
  return queryClient;
}
