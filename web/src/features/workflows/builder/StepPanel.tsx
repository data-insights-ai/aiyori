// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Stack } from '@data-insights-ai/ui';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import { usePhoneLayout, usePhoneLayoutOnOpen } from '../../../ui/media';
import { SideDialog } from '../../../ui/page/dialogs';
import {
  type WorkflowNode,
  Heading,
  StepForm,
  TriggerForm,
  at,
  pointer,
  useEditing,
  useKindLabel,
} from '../editor';
import { useSelection } from './selection';

/** The title of what is selected: "When", or the step's "Step 2: Post a message". */
function useSelectedTitle(): string | undefined {
  const { t } = useTranslation();
  const label = useKindLabel();
  const { definition } = useEditing();
  const { selected } = useSelection();
  if (selected[0] === 'trigger') return t('workflows.builder.triggerTitle');
  const node = at(definition, selected) as WorkflowNode | undefined;
  if (!node) return undefined;
  const n = Number(selected[selected.length - 1]) + 1;
  return t('workflows.editor.stepTitle', { n, kind: label('step', node.kind) });
}

/** The form of what is selected; each step's is its own, so that what was
 * typed in one never shows in the next. */
function SelectedForm() {
  const { selected } = useSelection();
  if (selected[0] === 'trigger') return <TriggerForm />;
  return <StepForm key={pointer(selected)} path={selected} role="step" />;
}

/**
 * The selected step's form (docs/explanation/workflows.md, "Authoring"): at a desk a panel
 * beside the list and the graph; on a phone, where the list stands
 * alone, a dialog over it that `onClose` (Done, Escape) closes, back to
 * the list. Turned to a desk's width, an open dialog stays until it is
 * closed. Its fields change the draft at once.
 */
export function StepPanel({ open, onClose }: { open: boolean; onClose: () => void }) {
  const phone = usePhoneLayout();
  const openedAsDialog = usePhoneLayoutOnOpen(open);
  const title = useSelectedTitle();
  const headingId = useId();
  if (title === undefined) return null;
  if (phone || openedAsDialog) {
    if (!open) return null;
    return (
      <SideDialog title={title} onClose={onClose}>
        <SelectedForm />
      </SideDialog>
    );
  }
  return (
    <section className="workflow-editor-card workflow-builder-panel" aria-labelledby={headingId}>
      <Stack gap={16}>
        <Heading level={2} id={headingId}>
          {title}
        </Heading>
        <SelectedForm />
      </Stack>
    </section>
  );
}
