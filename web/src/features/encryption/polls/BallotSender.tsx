// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect } from 'react';

import { useMyChannels } from '../../chat';
import { useMe } from '../../identity';
import { encryptionKeys } from '../keys';
import { useEncryptionStatus, useEngine } from '../queries';
import { hadSealed } from '../sealedChannels';
import { onWake } from './sender';

/** The soonest it looks again after a look that failed. */
const retryMs = 60_000;

/** Kept mounted by the signed-in frame: sends the ballots of anonymous
 * sealed polls when their time came, whatever page the person is on, and
 * nothing beside them. A ballot goes after its voter left their last
 * encrypted channel too: the channel's mark on this browser stays. Who
 * never had one loads no engine for it. */
export function BallotSender() {
  const me = useMe().data?.id;
  const encrypted = useMyChannels().data?.some((c) => c.encrypted) === true;
  const had = useQuery({
    queryKey: encryptionKeys.hadSealed(me ?? ''),
    queryFn: () => hadSealed(me ?? ''),
    enabled: me !== undefined && !encrypted,
  }).data;
  return encrypted || had === true ? <WithDevice /> : null;
}

function WithDevice() {
  const engine = useEngine();
  const queryClient = useQueryClient();
  const ready = useEncryptionStatus().data?.device === true;
  useEffect(() => {
    if (!engine || !ready) return;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let ended = false;
    const send = async () => {
      clearTimeout(timer);
      const next = await engine.sendAnonymousBallots().catch(() => Date.now() + retryMs);
      // From the device alone, no request.
      void queryClient.invalidateQueries({ queryKey: encryptionKeys.anonymousVotes });
      clearTimeout(timer);
      if (next !== undefined && !ended)
        timer = setTimeout(() => void send(), Math.max(0, next - Date.now()));
    };
    void send();
    const stop = onWake(() => void send());
    return () => {
      ended = true;
      stop();
      clearTimeout(timer);
    };
  }, [engine, ready, queryClient]);
  return null;
}
