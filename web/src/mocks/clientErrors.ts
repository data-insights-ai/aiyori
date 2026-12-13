// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The server's side of the client error reports: it keeps them, so tests
// and the e2e specs (window.mockClientErrors) see what a page reported.
// The page reports only while signed in, so the mock asks no session.
import type { components } from '../api/schema.gen';
import { http } from './http';

/** What pages reported, oldest first. */
export const clientErrors: components['schemas']['ClientError'][] = [];

export const clientErrorHandlers = [
  http.post('/client-errors', async ({ request, response }) => {
    clientErrors.push(await request.json());
    return response(204).empty();
  }),
];
