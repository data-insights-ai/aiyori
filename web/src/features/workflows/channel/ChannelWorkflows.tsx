// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Stack } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { useKeptState } from '../../../ui/keptState';
import { Collection } from '../../../ui/lists/collection';
import type { Channel } from '../../chat';
import { manages } from '../../chat/channels';
import { WorkflowEditor } from '../editor';
import { WorkflowLimits } from '../limits';
import { useChannelWorkflows } from '../queries';
import { WorkflowRecord, WorkflowRow, useOpenedWorkflow } from '../record';

/**
 * A channel's Workflows tab: its workflows, each with its state and whom
 * it acts for, a row opening the workflow with its runs, and the
 * channel's own limits under them. Everyone who reads the channel sees
 * them; its owners and admins act on them and create new ones in the
 * editor. Changes reach the page as
 * workflow.changed and workflow_run.changed; nothing polls.
 */
export function ChannelWorkflows({ channel, admin }: { channel: Channel; admin: boolean }) {
  const { t } = useTranslation();
  const list = useChannelWorkflows(channel.id);
  const opened = useOpenedWorkflow();
  // Kept beyond the tab, which the phone and desk layouts mount anew.
  const [creating, setCreating] = useKeptState<string>('workflows.creating');
  // The server says whether the policy lets owners create (403 else);
  // the editor tells them so when they save.
  const mayCreate = manages(channel, admin) && !channel.archived;
  return (
    <Stack gap={24}>
      <Collection
        title={t('workflows.tab')}
        note={t('workflows.list.intro')}
        newLabel={t('workflows.list.new')}
        onNew={
          mayCreate
            ? () => {
                setCreating(channel.id);
              }
            : undefined
        }
        pending={list.isPending}
        error={<ErrorText error={list.error} />}
        empty={
          list.data?.length === 0 && {
            title: t('workflows.list.none'),
            body: t('workflows.list.noneBody'),
          }
        }
      >
        {list.data?.map((w) => (
          <WorkflowRow
            key={w.id}
            workflow={w}
            onOpen={() => {
              opened.open(w.id);
            }}
          />
        ))}
      </Collection>
      <WorkflowLimits channel={channel} admin={admin} />
      <WorkflowRecord workflows={list.data} />
      {creating === channel.id && (
        <WorkflowEditor
          channelId={channel.id}
          onClose={() => {
            setCreating(undefined);
          }}
        />
      )}
    </Stack>
  );
}
