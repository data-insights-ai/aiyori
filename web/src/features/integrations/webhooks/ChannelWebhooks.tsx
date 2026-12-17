// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Notice, NoticeTitle, RecordDetail, Stack } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { Collection, RecordRow, useCreating, useOpened } from '../../../ui/lists/collection';
import type { Channel } from '../../chat';
import { ErrorText } from '../../../ui/ErrorText';
import { integrable, useTriggerLine, useWebhooks } from '..';
import { NewWebhookDialog } from './NewWebhookDialog';
import { WebhookDialog } from './WebhookDialog';

/** A channel's webhooks in its details, for its owners and admins (the
 * API refuses everyone else): "New webhook" creates one, each row opens
 * its webhook; an outgoing one shows as a trigger on its agent. */
export function ChannelWebhooks({ channel }: { channel: Channel }) {
  const { t } = useTranslation();
  const webhooks = useWebhooks(channel.id);
  const triggerLine = useTriggerLine();
  const creating = useCreating();
  const opened = useOpened<string>();
  const open = webhooks.data?.find((w) => w.id === opened.opened);
  if (!integrable(channel))
    return (
      <Notice variant="line" tone="warn">
        <NoticeTitle>{t('integrations.channel.notHere')}</NoticeTitle>
      </Notice>
    );
  return (
    <Stack gap={16}>
      <Collection
        error={<ErrorText error={webhooks.error} />}
        title={t('integrations.webhook.title')}
        note={t('integrations.webhook.intro')}
        newLabel={t('integrations.webhook.new')}
        onNew={creating.start}
        pending={webhooks.isPending}
        empty={
          webhooks.data?.length === 0 && {
            title: t('integrations.webhook.none'),
            body: t('integrations.webhook.noneBody'),
          }
        }
      >
        {webhooks.data?.map((hook) => (
          <RecordRow
            key={hook.id}
            title={hook.name}
            onOpen={() => {
              opened.open(hook.id);
            }}
          >
            <RecordDetail>
              {[
                t(`integrations.webhook.${hook.kind}`),
                hook.kind === 'outgoing' ? triggerLine(hook.accountId) : undefined,
                hook.privileged ? t('integrations.webhook.privileged') : undefined,
                hook.pausedAt !== undefined ? t('integrations.webhook.paused') : undefined,
              ]
                .filter(Boolean)
                .join(' · ')}
            </RecordDetail>
          </RecordRow>
        ))}
      </Collection>
      {open && <WebhookDialog hook={open} onClose={opened.close} />}
      {creating.opened && <NewWebhookDialog channelId={channel.id} onClose={creating.close} />}
    </Stack>
  );
}
