// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Integrations' part of the mock server: webhooks, service accounts'
// webhooks and commands.
import { commandHandlers } from './commands';
import { accountWebhookHandlers } from './accountWebhooks';
import { webhookHandlers } from './webhooks';

export const handlers = [...webhookHandlers, ...accountWebhookHandlers, ...commandHandlers];
