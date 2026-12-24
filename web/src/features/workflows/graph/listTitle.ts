// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import type { WorkflowKind } from '../queries';
import { type WorkflowNode, listsOf } from '../editor';

/** The title of a step's list: a parallel step's "Branch 1 of 3", a
 * condition's "Branch 1 of 2: If it holds", or the field's name of the
 * steps that recover and of a repeat step's round. The builder's list, a run's and the graph name it
 * alike. */
export function useListTitle(kinds: readonly WorkflowKind[]) {
  const { t } = useTranslation();
  return (node: WorkflowNode, field: string, branch?: number) => {
    if (branch !== undefined) {
      const count = ((node.branches as unknown[] | undefined) ?? []).length;
      return t('workflows.builder.branchOf', { n: branch + 1, count });
    }
    const branches = listsOf(node, kinds).filter(
      (f) => f.name !== 'recover' && f.control === 'steps',
    );
    const index = branches.findIndex((f) => f.name === field);
    const name = t(`workflows.field.${field}`);
    if (index < 0 || branches.length === 1) return name;
    return t('workflows.editor.branch', { n: index + 1, count: branches.length, name });
  };
}
