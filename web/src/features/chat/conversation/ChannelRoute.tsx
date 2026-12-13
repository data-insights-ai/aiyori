// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { getRouteApi, useRouter } from '@tanstack/react-router';

import { goUp } from '../../../ui/navigation/backStack';
import { ChannelPage } from './ChannelPage';

const route = getRouteApi('/signed-in/channels/$channelId');

/** /channels/$channelId, with ?thread=<id> for an open thread and
 * ?message=<id> for the message to jump to. The key starts a fresh page
 * per channel. Opening a thread adds a history entry; closing it goes
 * back to the channel's entry below, or replaces the thread's, so a back
 * after it never reopens the thread (backStack.ts). */
export function ChannelRoute() {
  const { channelId } = route.useParams();
  const { thread, message } = route.useSearch();
  const navigate = route.useNavigate();
  const { history } = useRouter();
  return (
    <ChannelPage
      key={channelId}
      channelId={channelId}
      thread={thread}
      target={message}
      onThread={(rootId) => {
        if (rootId !== undefined) void navigate({ search: { thread: rootId } });
        else if (!goUp(history, history.location.pathname))
          void navigate({ search: {}, replace: true });
      }}
    />
  );
}
