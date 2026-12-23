// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { FlowPlace } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { type Path, insertStep, moveStepTo, pointer, useEditing, useKindLabel } from '../editor';
import { WorkflowGraph, flowOf, useListTitle } from '../graph';
import { useSelection } from './selection';

// The builder's graph (docs/explanation/workflows.md, "Authoring"): the same
// definition as the list beside it, drawn as a flow on a desk. The list
// stays the phone's view and the graph's accessible twin; a parallel
// step's branches are added and removed in its form.

/** The graph of the draft, its selection the list's, and adds and moves
 * at its drop points, which change the draft as the list's do. */
export function BuilderGraph() {
  const { t } = useTranslation();
  const label = useKindLabel();
  const { definition, kinds, change, problemsAt, stepKinds } = useEditing();
  const title = useListTitle(kinds);
  const { selected, select, follow } = useSelection();
  const problemAt = (path: Path) => problemsAt(pointer(path))[0];
  const flow = flowOf(definition, kinds, {
    kindLabel: (kind) => label('step', kind),
    title,
    mark: (path) => {
      const problem = problemAt(path);
      return problem === undefined ? {} : { problem };
    },
  });
  const listOf = (at: FlowPlace): Path => (at.branch && flow.paths.get(at.branch)) || ['steps'];
  const palette = kinds
    .filter((k) => k.role === 'step' && (stepKinds === undefined || stepKinds.includes(k.kind)))
    .map((k) => ({ kind: k.kind, label: label('step', k.kind) }));
  return (
    <WorkflowGraph
      label={t('workflows.builder.graph')}
      flow={flow}
      definition={definition}
      triggerProblem={problemAt(['trigger'])}
      selected={selected}
      onSelect={select}
      kinds={palette}
      onAdd={(kind, at) => {
        const list = listOf(at);
        change((d) => insertStep(d, list, at.index, kind));
        follow([...list, at.index]);
      }}
      onMove={(id, to) => {
        const path = flow.paths.get(id);
        if (!path) return;
        const [next, moved] = moveStepTo(definition, path, listOf(to), to.index);
        change(() => next);
        follow(moved);
      }}
    />
  );
}
