// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { FlowEditor, flowEditorLabels } from '@data-insights-ai/ui';
import type { ComponentProps } from 'react';
import { useTranslation } from 'react-i18next';

import { pickLanguage } from '../../../i18n/i18n';
import { type Definition, type Path, useKindLabel } from '../editor';
import { type Flow, TRIGGER } from './flow';

const samePath = (a: Path, b: Path) => a.join('/') === b.join('/');

/** A workflow drawn as a flow, its trigger first, in the reader's
 * language; what is selected goes by its path. The builder adds what
 * changes the draft, a run's view nothing. */
export function WorkflowGraph({
  flow,
  definition,
  triggerProblem,
  selected,
  onSelect,
  ...editing
}: {
  label: string;
  flow: Flow;
  definition: Definition;
  triggerProblem?: string | undefined;
  selected: Path | undefined;
  onSelect: (path: Path) => void;
} & Pick<ComponentProps<typeof FlowEditor>, 'kinds' | 'onAdd' | 'onMove'>) {
  const { t, i18n } = useTranslation();
  const kindLabel = useKindLabel();
  const selectedId = selected && [...flow.paths].find(([, p]) => samePath(p, selected))?.[0];
  return (
    <FlowEditor
      labels={flowEditorLabels[pickLanguage([i18n.language])]}
      steps={flow.steps}
      trigger={{
        id: TRIGGER,
        kindLabel: kindLabel('trigger', definition.trigger.kind),
        title: t('workflows.builder.triggerTitle'),
        ...(triggerProblem === undefined ? {} : { problem: triggerProblem }),
      }}
      {...(selectedId === undefined ? {} : { selected: selectedId })}
      onSelect={(id) => {
        const path = flow.paths.get(id);
        if (path) onSelect(path);
      }}
      {...editing}
    />
  );
}
