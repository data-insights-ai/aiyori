// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Stack } from '@data-insights-ai/ui';

import type { Channel } from '../../chat';
import { MeetingFeeds } from '../../meetings';
import { ChannelWebhooks } from '../webhooks';

/** A conversation's integrations tab in its details: its meeting feeds and
 * its webhooks. */
export function ChannelIntegrationsTab({ channel }: { channel: Channel }) {
  return (
    <Stack gap={24}>
      <MeetingFeeds channelId={channel.id} connectable />
      <ChannelWebhooks channel={channel} />
    </Stack>
  );
}
