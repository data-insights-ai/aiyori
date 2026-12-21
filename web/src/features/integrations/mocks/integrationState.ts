// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { me, state as chat } from '../../chat/mocks/chatState';
import { mockAccounts } from '../../identity/mocks/identity';
import { seededAccount } from './integrationAccounts';

type Delivery = components['schemas']['Delivery'];
type AccountWebhook = components['schemas']['AccountWebhook'];

/** A slash command an integration registered before 0.5.0 that the
 * upgrade has not copied into a workflow yet: the server still lists and
 * runs it, and no operation changes it (ADR 0037). */
export interface RegisteredCommand {
  id: string;
  name: string;
  description: string;
  argumentHint: string;
  visibility: 'public' | 'private';
  accountId: string;
}

// The integrations mock's memory: service accounts' webhooks and their
// deliveries, and the registered commands, /deploy and /weather.
export const integrations = {
  deliveries: new Map<string, Delivery[]>(),
  commands: [] as RegisteredCommand[],
  // Service accounts' webhooks by account id.
  accountWebhooks: new Map<string, AccountWebhook>(),
  next: 0,
};

function integrationId(): string {
  integrations.next += 1;
  return `0193a5d0-0000-7000-b000-${integrations.next.toString().padStart(12, '0')}`;
}

export function secret(): string {
  return `whs_${crypto.randomUUID().replaceAll('-', '')}`;
}

/** A registered command as 0.4.9 left it; tests add one whose name a
 * workflow's command has. */
export function addCommand(
  command: Omit<RegisteredCommand, 'id' | 'accountId' | 'argumentHint'> & {
    argumentHint?: string;
    accountId?: string;
  },
): RegisteredCommand {
  const added: RegisteredCommand = {
    id: integrationId(),
    argumentHint: '',
    accountId: integrationId(),
    ...command,
  };
  integrations.commands.push(added);
  return added;
}

/** Logs a delivery, newest first, as the server lists them. */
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

/** May the caller manage a channel's integrations? Its owner or an admin. */
export function mayManage(channelId: string): boolean {
  const c = chat.channels.find((x) => x.id === channelId);
  return c !== undefined && (c.createdBy === me() || mockAccounts()[0]?.role === 'admin');
}

/** May integrations act in the channel? Not in direct or encrypted ones. */
export function integrable(channelId: string): boolean {
  const c = chat.channels.find((x) => x.id === channelId);
  return c !== undefined && c.kind !== 'direct' && !c.encrypted;
}

/** One page of a delivery log; the cursor is the offset of the next. */
export function deliveryPage(items: Delivery[], query: URLSearchParams) {
  const start = Number(query.get('cursor') ?? '0');
  const end = start + Number(query.get('limit') ?? '50');
  return {
    items: items.slice(start, end),
    ...(end < items.length ? { nextCursor: String(end) } : {}),
  };
}

/** Starts the integrations over with the demo; resetChatMock calls it
 * after the chat seed. */
export function resetIntegrations() {
  Object.assign(integrations, {
    deliveries: new Map(),
    commands: [],
    accountWebhooks: new Map(),
    next: 0,
  });
  addCommand({
    name: 'deploy',
    description: 'Deploy the main branch to an environment',
    argumentHint: '<environment>',
    visibility: 'public',
    accountId: seededAccount('Deploy').id,
  });
  addCommand({
    name: 'weather',
    description: 'The weather in a city, only for you',
    argumentHint: '<city>',
    visibility: 'private',
    accountId: seededAccount('Weather').id,
  });
}
