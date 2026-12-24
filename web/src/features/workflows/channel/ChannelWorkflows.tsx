// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Stack } from '@data-insights-ai/ui';
import { useNavigate } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import type { Channel } from '../../chat';
import { manages } from '../../chat/channels';
import { newWorkflowLink } from '../builderLink';
import { WorkflowLimits } from '../limits';
import { useChannelWorkflows } from '../queries';
import { WorkflowCollection } from '../record';
import { ChannelUpkeep } from '../upkeep';

/**
 * A channel's Workflows tab: its workflows, each with its state and whom
 * it acts for, a row opening the workflow with its runs, the channel's
 * upkeep for who may turn it on, and the channel's own limits. Everyone who reads the channel sees
 * them; its owners and admins act on them and create new ones in the
 * builder, a page of its own. Changes reach the page as
 * workflow.changed and workflow_run.changed; nothing polls.
 */
export function ChannelWorkflows({ channel, admin }: { channel: Channel; admin: boolean }) {
  const { t } = useTranslation();
  const list = useChannelWorkflows(channel.id);
  const navigate = useNavigate();
  // The server says whether the policy lets owners create (403 else);
  // the editor tells them so when they save.
  const mayCreate = manages(channel, admin) && !channel.archived;
  return (
    <Stack gap={24}>
      <WorkflowCollection
        workflows={list.data}
        pending={list.isPending}
        error={list.error}
        title={t('workflows.tab')}
        note={t('workflows.list.intro')}
        newLabel={t('workflows.list.new')}
        onNew={
          mayCreate
            ? () => {
                void navigate(newWorkflowLink(channel.id));
              }
            : undefined
        }
        empty={{ title: t('workflows.list.none'), body: t('workflows.list.noneBody') }}
      />
      {mayCreate && list.data && <ChannelUpkeep channelId={channel.id} workflows={list.data} />}
      <WorkflowLimits channel={channel} admin={admin} />
    </Stack>
  );
}
