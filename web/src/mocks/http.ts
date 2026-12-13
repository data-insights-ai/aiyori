// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { createOpenApiHttp } from 'openapi-msw';

import type { paths } from '../api/schema.gen';

// Mock handlers typed by the API contract: a handler for a path or a
// response shape that api/openapi.yaml does not have does not compile.
export const http = createOpenApiHttp<paths>({ baseUrl: '/api/v1' });
