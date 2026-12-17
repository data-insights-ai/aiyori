// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from '../../realtime/contract';
import { holdingKey } from '../../realtime/holding';
import { connectKeys, identityKeys, keyKeys, myServiceAccountKeys, signOnKeys } from './queries';

/** The queries an identity event makes stale; undefined for other events. */
export function identityEventKeys(event: RealtimeEvent): QueryKey[] | undefined {
  // A changed profile is news only to the lists of people that show it.
  if (event.type === 'profile.updated' && event.userId)
    return [holdingKey(identityKeys.users, event.userId)];
  // An agent's runtime changed with its opt-in or webhook (ADR 0040): the
  // lists of accounts that show it name its runtime.
  if (event.type === 'agent_runtime.changed')
    return event.userId
      ? [
          holdingKey(identityKeys.users, event.userId),
          holdingKey(myServiceAccountKeys, event.userId),
        ]
      : [];
  return byType[event.type];
}

const byType: Partial<Record<string, QueryKey[]>> = {
  // A new role changes who one is (the sidebar and the administration's
  // guard read it) and the administration's list of people.
  'role.changed': [identityKeys.me, identityKeys.users],
  'profile.updated': [identityKeys.users],
  'account.created': [identityKeys.users],
  // Another tab or an admin removed a passkey, and with it its sessions.
  'passkey.removed': [identityKeys.passkeys, identityKeys.sessions],
  // A session ended elsewhere (signed out, revoked): the list of devices,
  // and who one is, which fails, and so signs out, should it be this one.
  'session.ended': [identityKeys.sessions, identityKeys.me],
  // A key issued or revoked, one's own or, for admins, a service account's.
  'api_keys.changed': [keyKeys.mine, keyKeys.ofAccounts],
  'sign_on.changed': [signOnKeys.all],
  // An invitation issued or accepted, or its mail sent, failed or queued again.
  'invites.changed': [identityKeys.invites],
  // A connected tool asked to read for the person, or a request was
  // decided or ended: the notices, and the keys that show a standing one.
  'owner_access.changed': [connectKeys.ownerAccess, keyKeys.mine, keyKeys.ofAccounts],
  // A reconnect may have missed events. Ending a session or revoking a key
  // reconnects the account's connections on purpose (WithSessionsEnded,
  // WithKeyRevoked), so its session.ended or api_keys.changed often passes
  // while they are away: every identity query refetches.
  resync: [identityKeys.all],
};
