// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button } from '@data-insights-ai/ui';
import { Eye } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import type { Message } from '..';
import { useSetFollowing } from './messageActionQueries';

/** "Follow" on a thread's head, "Following" while the reader follows it.
 * The text says the state, so the button is no toggle (a toggle's name
 * stays); its description, shown on hover, says what a press does:
 * "Unfollow" while following. The thread's menu unfollows it too. */
export function FollowButton({ root }: { root: Message }) {
  const { t } = useTranslation();
  const set = useSetFollowing();
  if (root.following === undefined) return null;
  const following = root.following;
  return (
    <Button
      variant={following ? 'secondary' : 'ghost'}
      size="sm"
      title={t(following ? 'chat.thread.unfollowHint' : 'chat.thread.followHint')}
      loading={set.isPending}
      onClick={() => {
        set.mutate({ message: root, follow: !following });
      }}
    >
      <Eye aria-hidden />
      {t(following ? 'chat.thread.following' : 'chat.thread.follow')}
    </Button>
  );
}
