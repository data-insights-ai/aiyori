// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { setupServer } from 'msw/node';

import { mockHandlers } from './handlers';

export const server = setupServer(...(await mockHandlers()));
