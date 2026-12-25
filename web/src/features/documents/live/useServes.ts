// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useSealing } from '../../chat';
import type { LiveBlockPart } from '../../slots';

/** Whether a kind of live block shows in a conversation's documents: in an
 * end-to-end encrypted one only what is made for it. */
export function useServes(channelId: string) {
  const sealing = useSealing(channelId);
  return (part: LiveBlockPart) => sealing === 'plain' || part.sealed === true;
}
