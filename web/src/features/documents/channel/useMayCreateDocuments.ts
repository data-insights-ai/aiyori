// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Channel } from '../../chat';
import { useMe } from '../../identity';
import { useDocumentPolicy } from '../queries';

/** Whether the workspace's policy lets the signed-in person create documents
 * in a conversation, as the server holds them to it; whether they may post
 * there is asked apart. */
export function useMayCreateDocuments(channel: Channel | undefined): boolean {
  const me = useMe().data;
  const policy = useDocumentPolicy().data;
  if (!me || !policy || !channel) return false;
  return (
    policy.creators !== 'managers' ||
    me.role === 'admin' ||
    channel.role === 'owner' ||
    // A direct conversation has no owner: each of its people manages it.
    channel.kind === 'direct'
  );
}
