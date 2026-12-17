// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';

type User = components['schemas']['User'];

// The integration accounts of webhooks and slash commands: service
// accounts the directory lists, so their messages carry a name and the
// "App" badge. Kept apart from identity.ts so the chat seed can use them.
const accounts: User[] = [];
let next = 1;

/** Adds the account a new webhook or command posts as. */
export function addIntegrationAccount(displayName: string): User {
  const user: User = {
    id: `0193a5d0-0000-7000-a000-${String(next++).padStart(12, '0')}`,
    kind: 'service',
    runtime: 'none',
    displayName,
    role: 'member',
    createdAt: '2026-11-01T09:00:00Z',
    disabled: false,
  };
  accounts.push(user);
  return user;
}

export function integrationAccounts(): User[] {
  return accounts;
}

/** Forgets every account but the seeded ones: Deploy bot, CI, Deploy,
 * Weather, and the account the daily standup workflow writes as, a
 * keyless service account as the server makes it (ADR 0037). */
export function resetIntegrationAccounts() {
  accounts.length = 0;
  next = 1;
  for (const name of ['Deploy bot', 'CI', 'Deploy', 'Weather', 'Workflow: Daily standup'])
    addIntegrationAccount(name);
}
resetIntegrationAccounts();

/** A seeded account by its name. */
export function seededAccount(name: string): User {
  const user = accounts.find((u) => u.displayName === name);
  if (!user) throw new Error(`no integration account ${name}`);
  return user;
}
