// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Channel } from '../../chat';
import { useMe } from '../../identity';
import { useDocumentPolicy } from '../queries';

/** Whether the workspace's policy lets the signed-in person create documents
 * in a conversation, as the server holds them to it; whether they may post
 * there is asked apart. Undefined until the policy is known. */
export function useMayCreateDocuments(channel: Channel | undefined): boolean | undefined {
  const me = useMe().data;
  const policy = useDocumentPolicy().data;
  if (!me || !policy || !channel) return undefined;
  return (
    policy.creators !== 'managers' ||
    me.role === 'admin' ||
    channel.role === 'owner' ||
    // A direct conversation has no owner: each of its people manages it.
    channel.kind === 'direct'
  );
}
