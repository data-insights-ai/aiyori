// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Stack } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { useKeptState } from '../../../ui/keptState';
import { Collection } from '../../../ui/lists/collection';
import { AutoLoad } from '../../../ui/lists/LoadMore';
import { useChannel, useTitle } from '../../chat';
import { useLabels } from '../../chat/labels';
import { useMe } from '../../identity';
import { WorkflowEditor } from '../editor';
import { WorkflowPolicy } from '../policy';
import { type Workflow, useAllWorkflows, useWorkspaceWorkflows } from '../queries';
import { WorkflowRecord, WorkflowRow, useOpenedWorkflow } from '../record';

/**
 * /admin/workflows: every workspace workflow by its label, with the
 * channels it paused in, which the admins create and change in the
 * editor; then, a page at a time, every workflow of the
 * channels the admin reads, each with its channel and whom it acts for,
 * a row opening it as a channel's Workflows do; then the workspace's
 * policy for workflows.
 */
export function WorkflowsOverview() {
  const { t } = useTranslation();
  const spaces = useWorkspaceWorkflows();
  const list = useAllWorkflows();
  const opened = useOpenedWorkflow();
  // Kept beyond the page, which the phone and desk layouts mount anew.
  const [creating, setCreating] = useKeptState<boolean>('workflows.creatingWorkspace');
  const ofWorkspace = spaces.data?.pages.flatMap((p) => p.items);
  const byLabel = useByLabel(ofWorkspace);
  const ofChannels = list.data?.pages.flatMap((p) => p.items);
  const workflows = ofWorkspace && ofChannels && [...ofWorkspace, ...ofChannels];
  const open = (w: Workflow) => () => {
    opened.open(w.id);
  };
  return (
    <Stack gap={24}>
      <Collection
        title={t('workflows.overview.workspaceTitle')}
        note={t('workflows.overview.workspaceIntro')}
        newLabel={t('workflows.overview.newWorkspace')}
        onNew={() => {
          setCreating(true);
        }}
        pending={spaces.isPending}
        error={<ErrorText error={spaces.error} />}
        empty={
          byLabel?.length === 0 && {
            title: t('workflows.overview.noWorkspace'),
            body: t('workflows.overview.noWorkspaceBody'),
          }
        }
      >
        {byLabel?.map((w) => (
          <WorkflowRow key={w.id} workflow={w} onOpen={open(w)} />
        ))}
        <AutoLoad list={spaces} />
      </Collection>
      <Collection
        title={t('workflows.overview.channelsTitle')}
        note={t('workflows.overview.intro')}
        pending={list.isPending}
        error={<ErrorText error={list.error} />}
        empty={
          ofChannels?.length === 0 && {
            title: t('workflows.overview.none'),
            body: t('workflows.overview.noneBody'),
          }
        }
      >
        {ofChannels?.map((w) => (
          <OverviewRow key={w.id} workflow={w} onOpen={open(w)} />
        ))}
        <AutoLoad list={list} />
      </Collection>
      <WorkflowPolicy />
      <WorkflowRecord
        workflows={workflows}
        channelOf={(w) => (w.channelId ? <ChannelName channelId={w.channelId} /> : undefined)}
      />
      {creating && (
        <WorkflowEditor
          channelId={undefined}
          onClose={() => {
            setCreating(undefined);
          }}
        />
      )}
    </Stack>
  );
}

/** Workspace workflows by their label's name, then their own. */
function useByLabel(workflows: Workflow[] | undefined) {
  const labels = useLabels().data;
  const name = (w: Workflow) => labels?.find((l) => l.id === w.labelId)?.name ?? '';
  return workflows?.toSorted(
    (a, b) => name(a).localeCompare(name(b)) || a.name.localeCompare(b.name),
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
    <WorkflowRow
      workflow={workflow}
      place={useChannelName(workflow.channelId ?? '')}
      onOpen={onOpen}
    />
  );
}
