// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { isId, type LiveBlockParams, only } from '../../slots';

/** What a `recent` block shows, as the server's schema has it: the digest
 * of one channel. */
export interface RecentParams {
  channelId: string;
}

export const isRecentParams = (p: LiveBlockParams): p is LiveBlockParams & RecentParams =>
  only(p, ['channelId']) && isId(p.channelId);
