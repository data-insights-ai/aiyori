// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type ReactNode, useState } from 'react';

import type { Workflow } from '../queries';
import { useOpenedWorkflow } from './link';
import { RunView } from './RunView';
import { StartRun } from './StartRun';
import { WorkflowDialog } from './WorkflowDialog';

/**
 * The workflow the address opens (`?workflow=`), as its dialog, the run it
 * names (`&run=`) or the start of a command's run; nothing while it names
 * none of `workflows`. Opening a run and going back are steps of the
 * address, so the browser's Back leads back too.
 */
export function WorkflowRecord({
  workflows,
  channelOf,
}: {
  workflows: readonly Workflow[] | undefined;
  /** The workflow's channel by name, where the page does not name it. */
  channelOf?: (w: Workflow) => ReactNode;
}) {
  const opened = useOpenedWorkflow();
  const [starting, setStarting] = useState(false);
  const workflow = workflows?.find((w) => w.id === opened.workflow);
  if (!workflow) return null;
  if (opened.run) {
    return (
      <RunView
        workflow={workflow}
        runId={opened.run}
        onBack={() => {
          opened.open(workflow.id);
        }}
        onClose={opened.close}
      />
    );
  }
  if (starting) {
    return (
      <StartRun
        workflow={workflow}
        onStarted={(runId) => {
          setStarting(false);
          opened.open(workflow.id, runId);
        }}
        onClose={() => {
          setStarting(false);
        }}
      />
    );
  }
  return (
    <WorkflowDialog
      workflow={workflow}
      channel={channelOf?.(workflow)}
      onRun={(runId) => {
        opened.open(workflow.id, runId);
      }}
      onStart={() => {
        setStarting(true);
      }}
      onClose={opened.close}
    />
  );
}
