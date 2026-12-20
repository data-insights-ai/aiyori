// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type ReactNode, useLayoutEffect, useRef, useState } from 'react';

import { useKeptState } from '../../../ui/keptState';
import { WorkflowEditor } from '../editor';
import type { Workflow } from '../queries';
import { useOpenedWorkflow } from './link';
import { RunView } from './RunView';
import { StartRun } from './StartRun';
import { type Back, WorkflowDialog } from './WorkflowDialog';

/**
 * The workflow the address opens (`?workflow=`), as its dialog, the run it
 * names (`&run=`), the start of a command's run or the editor of its
 * trigger and steps; nothing while it names
 * none of `workflows`. Opening a run and going back are steps of the
 * address, so the browser's Back leads back too.
 *
 * These dialogs replace each other, so none of them knows what opened
 * the record: closing the editor or the start of a run focuses the
 * record's button that opened it, and closing the record its row
 * (ui/page/dialogs.tsx: focus returns to what opened it).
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
  // The action whose dialog closed last, of the workflow it was taken on:
  // another workflow, opened from its row, starts without it.
  const [closed, setBack] = useState<{ workflow: string; action: Back }>();
  // Kept beyond this part, which the phone and desk layouts mount anew.
  const [editing, setEditing] = useKeptState<string>('workflows.editing');
  const workflow = workflows?.find((w) => w.id === opened.workflow);
  // The record's end, by its close or the browser's Back, and the next
  // action forget it too.
  useReturnFocus(workflow?.id, setBack);
  if (!workflow) return null;
  const close = opened.close;
  if (editing === workflow.id) {
    return (
      <WorkflowEditor
        channelId={workflow.scope === 'channel' ? workflow.channelId : undefined}
        personal={workflow.scope === 'person'}
        workflow={workflow}
        onClose={() => {
          setEditing(undefined);
          setBack({ workflow: workflow.id, action: 'edit' });
        }}
      />
    );
  }
  if (opened.run) {
    return (
      <RunView
        workflow={workflow}
        runId={opened.run}
        onBack={() => {
          opened.open(workflow.id);
        }}
        onClose={close}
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
          setBack({ workflow: workflow.id, action: 'start' });
        }}
      />
    );
  }
  return (
    <WorkflowDialog
      workflow={workflow}
      channel={channelOf?.(workflow)}
      back={closed?.workflow === workflow.id ? closed.action : undefined}
      onRun={(runId) => {
        setBack(undefined);
        opened.open(workflow.id, runId);
      }}
      onStart={() => {
        setBack(undefined);
        setStarting(true);
      }}
      onEdit={() => {
        setBack(undefined);
        setEditing(workflow.id);
      }}
      onClose={close}
    />
  );
}

/**
 * Focuses what had the focus as the record of `shown` opened (its row)
 * once the record closes, if nothing else took it: whichever of its
 * dialogs is open then may not be the one that row opened. Taken in a
 * layout effect, before the dialog moves the focus in. `onEnd` (a state
 * setter, so it stays the same) runs as the record ends, however it
 * ends: its close or the browser's Back.
 */
function useReturnFocus(shown: string | undefined, onEnd: (none: undefined) => void) {
  const opener = useRef<HTMLElement | null>(null);
  useLayoutEffect(() => {
    if (shown === undefined) return;
    const at = document.activeElement;
    opener.current = at instanceof HTMLElement && at !== document.body ? at : null;
    return () => {
      onEnd(undefined);
      const now = document.activeElement;
      if (now === null || now === document.body) opener.current?.focus({ preventScroll: true });
    };
  }, [shown, onEnd]);
}
