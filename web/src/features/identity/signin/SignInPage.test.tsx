// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import {
  RouterProvider,
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
} from '@tanstack/react-router';
import { render, screen, waitFor } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { createQueryClient } from '../../../app/queryClient';
import { http } from '../../../mocks/http';
import { server } from '../../../mocks/server';
import { forgetAfterSignIn, rememberAfterSignIn } from '../afterSignIn';
import { ceremonies } from '../webauthn';
import { SignInPage } from './SignInPage';

test('signing in goes on to the page that was asked for, by a provider too', async () => {
  const starts: unknown[] = [];
  server.use(
    http.post('/sign-on/providers/{providerId}/start', async ({ request, response }) => {
      starts.push(await request.json());
      // Only a fragment: jsdom does not leave the document.
      return response(200).json({ url: `${window.location.href}#provider` });
    }),
  );
  vi.spyOn(ceremonies, 'getPasskey').mockResolvedValue({ id: 'credential' });
  rememberAfterSignIn('/settings/devices');
  const root = createRootRoute();
  const router = createRouter({
    history: createMemoryHistory({ initialEntries: ['/sign-in'] }),
    routeTree: root.addChildren([
      createRoute({ getParentRoute: () => root, path: '/sign-in', component: SignInPage }),
      createRoute({
        getParentRoute: () => root,
        path: '/settings/devices',
        component: () => <p>devices</p>,
      }),
    ]),
  });
  render(
    <QueryClientProvider client={createQueryClient()}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  await userEvent.click(await screen.findByRole('button', { name: 'Sign in with Example SSO' }));
  await waitFor(() => {
    // Back to the sign-in page, which knows the page asked for.
    expect(starts).toEqual([{ redirectTo: '/sign-in' }]);
  });
  await userEvent.click(screen.getByRole('button', { name: 'Sign in with a passkey' }));
  expect(await screen.findByText('devices')).toBeInTheDocument();
  forgetAfterSignIn();
});
