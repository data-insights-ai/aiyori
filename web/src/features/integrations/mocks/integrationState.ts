// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { state as chat } from '../../chat/mocks/chatState';
import { addIntegrationAccount, seededAccount } from './integrationAccounts';
import { mockAccounts } from '../../identity/mocks/identity';
import { mockRealtime } from '../../../mocks/realtime';

type Webhook = components['schemas']['Webhook'];
type Delivery = components['schemas']['Delivery'];
type SlashCommand = components['schemas']['SlashCommand'];
type AccountWebhook = components['schemas']['AccountWebhook'];

// The integrations mock's memory: webhooks, service accounts' webhooks,
// slash commands and their logs, seeded with a demo in #engineering.
export const integrations = {
  webhooks: [] as Webhook[],
  deliveries: new Map<string, Delivery[]>(),
  commands: [] as SlashCommand[],
  commandDeliveries: new Map<string, Delivery[]>(),
  // Service accounts' webhooks by account id.
  accountWebhooks: new Map<string, AccountWebhook>(),
  next: 0,
};

const at = '2026-11-01T09:00:00Z';

function integrationId(): string {
  integrations.next += 1;
  return `0193a5d0-0000-7000-b000-${integrations.next.toString().padStart(12, '0')}`;
}

export function secret(): string {
  return `whs_${crypto.randomUUID().replaceAll('-', '')}`;
}

/** The URL an incoming webhook posts to, token included. */
export function hookUrl(webhookId: string, token: string): string {
  return `${window.location.origin}/api/v1/hooks/${webhookId}?token=${token}`;
}

export function addWebhook(
  channelId: string,
  kind: Webhook['kind'],
  name: string,
  extra: {
    url?: string;
    triggerWords?: string[];
    allowOverrides?: boolean;
    bearerTokenSet?: boolean;
    accountId?: string;
    createdBy?: { id: string; role: string };
  } = {},
): Webhook {
  const accountId = extra.accountId ?? addIntegrationAccount(name).id;
  const creator = extra.createdBy ?? mockAccounts()[0];
  const hook: Webhook = {
    id: integrationId(),
    kind,
    channelId,
    name,
    accountId,
    triggerWords: extra.triggerWords ?? [],
    privileged: creator?.role === 'admin',
    allowOverrides: extra.allowOverrides ?? false,
    bearerTokenSet: extra.bearerTokenSet ?? false,
    createdBy: creator?.id ?? '',
    createdAt: new Date().toISOString(),
    ...(extra.url === undefined ? {} : { url: extra.url }),
  };
  integrations.webhooks.push(hook);
  chat.members.get(channelId)?.add(accountId);
  return hook;
}

export function addCommand(
  body: components['schemas']['SlashCommandRequest'],
  accountId = addIntegrationAccount(body.name).id,
  bearer = false,
): SlashCommand {
  const command: SlashCommand = {
    id: integrationId(),
    name: body.name,
    description: body.description,
    argumentHint: body.argumentHint ?? '',
    url: body.url,
    visibility: body.visibility,
    accountId,
    bearerTokenSet: bearer,
    createdBy: mockAccounts()[0]?.id ?? '',
    createdAt: at,
  };
  integrations.commands.push(command);
  return command;
}

/** Logs a delivery or a call, newest first, as the server lists them. */
export function logDelivery(
  log: Map<string, Delivery[]>,
  ownerId: string,
  status: Delivery['status'],
  extra: Partial<Delivery> = {},
): Delivery {
  const now = new Date().toISOString();
  const delivery: Delivery = {
    id: integrationId(),
    status,
    attempts: status === 'pending' ? 0 : 1,
    createdAt: now,
    updatedAt: now,
    ...(status === 'delivered' ? { statusCode: 200 } : {}),
    ...extra,
  };
  log.set(ownerId, [delivery, ...(log.get(ownerId) ?? [])]);
  return delivery;
}

/** An outgoing webhook delivers a message: the log entry and its realtime
 * event, as the server's worker would send them. Tests call it. */
export function mockDelivery(webhookId: string, status: Delivery['status'] = 'delivered') {
  const hook = integrations.webhooks.find((w) => w.id === webhookId);
  if (!hook) return;
  logDelivery(integrations.deliveries, webhookId, status);
  mockRealtime.emit(`channel:${hook.channelId}`, {
    type: 'delivery.updated',
    channelId: hook.channelId,
    webhookId,
  });
}

/** Starts the integrations over with the demo; resetChatMock calls it
 * after the chat seed, whose #engineering it uses. */
export function resetIntegrations() {
  Object.assign(integrations, {
    webhooks: [],
    deliveries: new Map(),
    commands: [],
    commandDeliveries: new Map(),
    accountWebhooks: new Map(),
    next: 0,
  });
  const engineering = chat.channels.find((c) => c.name === 'engineering');
  if (!engineering) return;
  addWebhook(engineering.id, 'incoming', 'Deploy bot', {
    accountId: seededAccount('Deploy bot').id,
  });
  const ci = addWebhook(engineering.id, 'outgoing', 'CI', {
    url: 'https://ci.example.org/aiyori',
    triggerWords: ['!build', '!test'],
    accountId: seededAccount('CI').id,
    // Bob owns #engineering but is no admin: his webhook is not privileged.
    createdBy: mockAccounts()[1] ?? { id: '', role: 'member' },
  });
  logDelivery(integrations.deliveries, ci.id, 'delivered', { createdAt: at, updatedAt: at });
  logDelivery(integrations.deliveries, ci.id, 'failed', {
    attempts: 5,
    statusCode: 500,
    error: 'status 500',
  });
  logDelivery(integrations.deliveries, ci.id, 'pending', {
    attempts: 1,
    statusCode: 503,
    error: 'status 503',
    nextAttemptAt: new Date(Date.now() + 60_000).toISOString(),
  });
  seedCommands();
}

function seedCommands() {
  const deploy = addCommand(
    {
      name: 'deploy',
      description: 'Deploy the main branch to an environment',
      argumentHint: '<environment>',
      url: 'https://deploy.internal.example.org:8443/aiyori',
      visibility: 'public',
    },
    seededAccount('Deploy').id,
  );
  logDelivery(integrations.commandDeliveries, deploy.id, 'delivered');
  addCommand(
    {
      name: 'weather',
      description: 'The weather in a city, only for you',
      argumentHint: '<city>',
      url: 'https://weather.example.org/aiyori',
      visibility: 'private',
    },
    seededAccount('Weather').id,
  );
}
