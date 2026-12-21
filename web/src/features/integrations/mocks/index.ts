// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Integrations' part of the mock server: service accounts' webhooks and
// the commands of the composer's menu.
import { commandHandlers } from './commands';
import { accountWebhookHandlers } from './accountWebhooks';

export const handlers = [...accountWebhookHandlers, ...commandHandlers];
