// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Channel } from '../chat';

/** Whether integrations can act in a conversation: not in a direct or an
 * end-to-end encrypted one, whose messages the server may not pass on. */
export function integrable(channel: Channel): boolean {
  return channel.kind !== 'direct' && !channel.encrypted;
}
