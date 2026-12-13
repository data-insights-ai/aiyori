// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { setupWorker } from 'msw/browser';

import { mockHandlers } from './handlers';
import { mockSchedulerTick } from '../features/scheduledmessages/mocks/laterState';

export const worker = setupWorker(...(await mockHandlers()));

// The api's scheduler, played in the browser: what is due goes out within
// a few seconds. Tests call mockSchedulerTick themselves.
setInterval(() => {
  mockSchedulerTick();
}, 5000);
