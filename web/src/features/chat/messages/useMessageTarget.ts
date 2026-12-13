// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type QueryClient, useQuery } from '@tanstack/react-query';
import { useEffect, useLayoutEffect, useRef, useState } from 'react';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import { chatKeys, type Message, openMessagesAt } from '..';

/** A linked message's state: absent (or left behind by a jump to the
 * newest), being brought into the list, listed, or lost (gone, in another
 * channel, or only in a thread). */
export type TargetState = 'none' | 'seeking' | 'listed' | 'lost';

/** A list a target can be in: whether a message belongs to it, and how
 * to open its pages around one. */
export interface TargetList {
  belongs: (m: Message) => boolean;
  open: (messageId: string) => Promise<boolean>;
}

/** The channel's list: its messages and replies also sent to it. */
export function channelList(queryClient: QueryClient, channelId: string): TargetList {
  return {
    belongs: (m) => inChannel(m, channelId),
    open: (id) => openMessagesAt(queryClient, channelId, { around: id }),
  };
}

/**
 * Brings the message `?message=` names into a list, the channel's or a
 * thread's. It asks for the message first, so a link to a message the
 * list does not hold (another channel's, a reply that shows only in its
 * thread) loads no page for it; one the newest page does not hold opens
 * the pages around it, in one request however far back it is.
 */
export function useMessageTarget(
  list: TargetList,
  target: string | undefined,
  items: Message[],
  loaded: boolean,
): TargetState {
  const message = useQuery({
    queryKey: chatKeys.message(target ?? ''),
    enabled: target !== undefined,
    retry: false,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/messages/{messageId}', {
        params: { path: { messageId: target ?? '' } },
      });
      if (error) fail(error, response);
      return data;
    },
  });
  const [opened, setOpened] = useState<{ target: string; ok: boolean }>();
  const listed = target !== undefined && items.some((m) => m.id === target);
  const belongs = message.data !== undefined && list.belongs(message.data);
  const open = target !== undefined && !listed && belongs && loaded && opened?.target !== target;
  const latest = useRef(list);
  useLayoutEffect(() => {
    latest.current = list;
  });
  useEffect(() => {
    if (!open) return;
    void latest.current.open(target).then((ok) => {
      setOpened({ target, ok });
    });
  }, [open, target]);
  return stateOf({
    target,
    listed,
    belongs,
    message,
    opened: opened?.target === target ? opened : undefined,
  });
}

function stateOf(s: {
  target: string | undefined;
  listed: boolean;
  belongs: boolean;
  message: { isError: boolean; isSuccess: boolean };
  opened: { ok: boolean } | undefined;
}): TargetState {
  if (s.target === undefined) return 'none';
  if (s.listed) return 'listed';
  if (s.message.isError || (s.message.isSuccess && !s.belongs)) return 'lost';
  if (s.opened) return s.opened.ok ? 'none' : 'lost';
  return 'seeking';
}

/** Whether a message shows in the channel's list: of this channel, and
 * not a reply that stays in its thread. */
function inChannel(m: Message, channelId: string): boolean {
  return m.channelId === channelId && (m.threadRootId === undefined || m.alsoInChannel === true);
}
