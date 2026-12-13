// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useNavigate, useRouterState } from '@tanstack/react-router';

import { useHideConversation } from './sections';

/** Closes a direct or group conversation in the sidebar (Mattermost's
 * "Close conversation", Slack's "Hide"): it leaves the sidebar until a
 * new message arrives. An open one is left for the conversations first,
 * since the sidebar keeps the open conversation and opening one shows it. */
export function useCloseConversation(channelId: string) {
  const hide = useHideConversation();
  const navigate = useNavigate();
  const active = useRouterState({
    select: (s) => s.location.pathname === `/channels/${channelId}`,
  });
  return () => {
    const left = active ? navigate({ to: '/channels' }) : Promise.resolve();
    void left.then(() => {
      hide.mutate({ channelId, hidden: true });
    });
  };
}
