// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Stack } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { Collection } from '../../../ui/lists/collection';
import { AutoLoad } from '../../../ui/lists/LoadMore';
import { useChannel, useTitle } from '../../chat';
import { useMe } from '../../identity';
import { WorkflowPolicy } from '../policy';
import { type Workflow, useAllWorkflows } from '../queries';
import { WorkflowRecord, WorkflowRow, useOpenedWorkflow } from '../record';

/**
 * /admin/workflows: every workflow of the channels the admin reads, each
 * with its channel and whom it acts for, a row opening it as a channel's
 * Workflows do; then the workspace's policy for workflows.
 */
export function WorkflowsOverview() {
  const { t } = useTranslation();
  const list = useAllWorkflows();
  const opened = useOpenedWorkflow();
  const workflows = list.data?.pages.flatMap((p) => p.items);
  return (
    <Stack gap={24}>
      <Collection
        title={t('workflows.overview.title')}
        note={t('workflows.overview.intro')}
        pending={list.isPending}
        error={<ErrorText error={list.error} />}
        empty={
          workflows?.length === 0 && {
            title: t('workflows.overview.none'),
            body: t('workflows.overview.noneBody'),
          }
        }
      >
        {workflows?.map((w) => (
          <OverviewRow
            key={w.id}
            workflow={w}
            onOpen={() => {
              opened.open(w.id);
            }}
          />
        ))}
        <AutoLoad list={list} />
      </Collection>
      <WorkflowPolicy />
      <WorkflowRecord
        workflows={workflows}
        channelOf={(w) => <ChannelName channelId={w.channelId} />}
      />
    </Stack>
  );
}

/** A channel's name as the sidebar shows it, once it is read. */
function useChannelName(channelId: string) {
  const channel = useChannel(channelId).data;
  const title = useTitle();
  const me = useMe().data?.id ?? '';
  return channel ? title(channel, me) : undefined;
}

function ChannelName({ channelId }: { channelId: string }) {
  return <>{useChannelName(channelId)}</>;
}

function OverviewRow({ workflow, onOpen }: { workflow: Workflow; onOpen: () => void }) {
  return (
    <WorkflowRow workflow={workflow} place={useChannelName(workflow.channelId)} onOpen={onOpen} />
  );
}
