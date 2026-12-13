// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { RouterProvider } from '@tanstack/react-router';

import { AppliedPreferences } from '../features/people/preferences';
import { PartBoundary } from '../ui/PartBoundary';
import { UpdateDialog } from '../worker/WorkerNotices';
import { RequiredUpdate } from './release/RequiredUpdate';
import { queryClient as appQueryClient, router as appRouter } from './router';

/** The app. The last error boundary holds everything but the update
 * dialogs, which so survive any failure and still offer or require the
 * new version; the router keeps one around every page, the shell around
 * each part. */
export function App({
  router = appRouter,
  queryClient = appQueryClient,
}: {
  router?: typeof appRouter;
  queryClient?: QueryClient;
}) {
  return (
    <QueryClientProvider client={queryClient}>
      <PartBoundary>
        <AppliedPreferences>
          <RouterProvider router={router} />
        </AppliedPreferences>
      </PartBoundary>
      <UpdateDialog />
      <RequiredUpdate />
    </QueryClientProvider>
  );
}
