// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  type FlowBranch,
  type FlowPlace,
  type FlowStep,
  FlowEditor,
  flowEditorLabels,
} from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { pickLanguage } from '../../../i18n/i18n';
import {
  type Definition,
  type Path,
  type WorkflowNode,
  at,
  insertStep,
  listsOf,
  moveStepTo,
  pointer,
  useEditing,
  useKindLabel,
} from '../editor';
import { useListTitle } from './Outline';
import { samePath, useSelection } from './selection';

// The builder's graph (docs/explanation/workflows.md, "Authoring"): the same definition as
// the list beside it, drawn as a flow on a desk. A step is named by its
// path, a branch by the path of its list, so every change maps back to
// the draft. The list stays the phone's view and the graph's accessible
// twin; a parallel step's branches are added and removed in its form.

const TRIGGER = 'trigger';

/** The definition as the graph's steps, and the path of each step and
 * each branch's list by its id. */
interface Flow {
  steps: FlowStep[];
  paths: Map<string, Path>;
}

/** How the graph names a kind, a step's first problem and a list. */
interface Names {
  kindLabel: (kind: string) => string;
  problemAt: (path: Path) => string | undefined;
  title: ReturnType<typeof useListTitle>;
}

function flowOf(
  definition: Definition,
  kinds: Parameters<typeof listsOf>[1],
  { kindLabel, problemAt, title }: Names,
): Flow {
  const paths = new Map<string, Path>([[TRIGGER, [TRIGGER]]]);
  const walk = (list: Path): FlowStep[] => {
    const nodes = (at(definition, list) as WorkflowNode[] | undefined) ?? [];
    return nodes.map((node, i) => {
      const path = [...list, i];
      // A step goes by its own id, which stays with it as it moves (the
      // graph says where a moved step went); one given twice, by its path.
      const own = typeof node.id === 'string' ? node.id : '';
      const id = own !== '' && !paths.has(own) ? own : pointer(path);
      paths.set(id, path);
      const branches: FlowBranch[] = listsOf(node, kinds).flatMap((f) => {
        if (f.control !== 'branches')
          return [branchOf(`${id}/${f.name}`, [...path, f.name], title(node, f.name))];
        const all = (node.branches as unknown[] | undefined) ?? [];
        return all.map((_, b) =>
          branchOf(`${id}/${String(b)}`, [...path, f.name, b, 'steps'], title(node, f.name, b)),
        );
      });
      const problem = problemAt(path);
      return {
        id,
        kindLabel: kindLabel(node.kind),
        // The id the step's values go by (steps.<id>), as its form names it.
        title: own === '' ? String(i + 1) : own,
        ...(problem === undefined ? {} : { problem }),
        ...(branches.length > 0 ? { branches } : {}),
      };
    });
  };
  const branchOf = (id: string, list: Path, label: string): FlowBranch => {
    paths.set(id, list);
    return { id, label, steps: walk(list) };
  };
  return { steps: walk(['steps']), paths };
}

/** The graph of the draft, its selection the list's, and adds and moves
 * at its drop points, which change the draft as the list's do. */
export function BuilderGraph() {
  const { t, i18n } = useTranslation();
  const label = useKindLabel();
  const title = useListTitle();
  const { definition, kinds, change, problemsAt, stepKinds } = useEditing();
  const { selected, select, follow } = useSelection();
  const problemAt = (path: Path) => problemsAt(pointer(path))[0];
  const { steps, paths } = flowOf(definition, kinds, {
    kindLabel: (kind) => label('step', kind),
    problemAt,
    title,
  });
  const listOf = (at: FlowPlace): Path => (at.branch && paths.get(at.branch)) || ['steps'];
  const palette = kinds
    .filter((k) => k.role === 'step' && (stepKinds === undefined || stepKinds.includes(k.kind)))
    .map((k) => ({ kind: k.kind, label: label('step', k.kind) }));
  const triggerProblem = problemAt([TRIGGER]);
  const selectedId = [...paths].find(([, p]) => samePath(p, selected))?.[0];
  return (
    <FlowEditor
      label={t('workflows.builder.graph')}
      labels={flowEditorLabels[pickLanguage([i18n.language])]}
      steps={steps}
      trigger={{
        id: TRIGGER,
        kindLabel: label('trigger', definition.trigger.kind),
        title: t('workflows.builder.triggerTitle'),
        ...(triggerProblem === undefined ? {} : { problem: triggerProblem }),
      }}
      kinds={palette}
      {...(selectedId === undefined ? {} : { selected: selectedId })}
      onSelect={(id) => {
        const path = paths.get(id);
        if (path) select(path);
      }}
      onAdd={(kind, at) => {
        const list = listOf(at);
        change((d) => insertStep(d, list, at.index, kind));
        follow([...list, at.index]);
      }}
      onMove={(id, to) => {
        const path = paths.get(id);
        if (!path) return;
        const [next, moved] = moveStepTo(definition, path, listOf(to), to.index);
        change(() => next);
        follow(moved);
      }}
    />
  );
}
