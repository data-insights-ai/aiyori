// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { FlowBranch, FlowStep } from '@data-insights-ai/ui';

import type { WorkflowKind } from '../queries';
import { type Definition, type Path, type WorkflowNode, at, pointer, stepListsOf } from '../editor';
import type { useListTitle } from './listTitle';

// A definition as the design system's flow (docs/explanation/workflows.md,
// "Authoring"): the builder's graph and a run's draw the same steps. A
// step is named by its path, a branch by the path of its list, so what a
// person picks maps back to the definition.

export const TRIGGER = 'trigger';

/** The definition as the graph's steps, and the path of each step and
 * each branch's list by its id. */
export interface Flow {
  steps: FlowStep[];
  paths: Map<string, Path>;
}

/** How the graph names a kind and a list, and what it shows of a step
 * beside its name: its first problem, or its state in a run. */
export interface FlowNames {
  kindLabel: (kind: string) => string;
  title: ReturnType<typeof useListTitle>;
  mark: (path: Path) => Pick<FlowStep, 'problem' | 'state'>;
  /** What a run adds to a list's title: whether it was taken. */
  branchLabel?: (title: string, list: Path) => string;
}

export function flowOf(
  definition: Definition,
  kinds: readonly WorkflowKind[],
  { kindLabel, title, mark, branchLabel = (name) => name }: FlowNames,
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
      const branches = stepListsOf(node, path, kinds).map((l): FlowBranch => {
        const branchId = `${id}/${l.branch === undefined ? l.field : String(l.branch)}`;
        paths.set(branchId, l.list);
        return {
          id: branchId,
          label: branchLabel(title(node, l.field, l.branch), l.list),
          steps: walk(l.list),
        };
      });
      return {
        id,
        kindLabel: kindLabel(node.kind),
        // The id the step's values go by (steps.<id>), as its form names it.
        title: own === '' ? String(i + 1) : own,
        ...mark(path),
        ...(branches.length > 0 ? { branches } : {}),
      };
    });
  };
  return { steps: walk(['steps']), paths };
}
