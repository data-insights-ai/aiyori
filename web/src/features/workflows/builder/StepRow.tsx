// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Badge, Button, Toolbar } from '@data-insights-ai/ui';
import { type ReactNode, useId } from 'react';
import { useTranslation } from 'react-i18next';

import {
  type Path,
  type WorkflowNode,
  Heading,
  at,
  pointer,
  samePath,
  targetsOf,
  useEditing,
  useKindLabel,
} from '../editor';
import { useSelection } from './selection';

/**
 * A step in the list: its title, which opens its form in the panel, a
 * mark while validateWorkflow finds problems in it, and Move up, Move
 * down, Move to branch and Remove; then what it holds (`children`).
 */
export function StepRow({
  path,
  n,
  count,
  depth,
  onMove,
  onRemove,
  children,
}: {
  path: Path;
  n: number;
  count: number;
  depth: number;
  onMove: (delta: -1 | 1) => void;
  onRemove: () => void;
  children: ReactNode;
}) {
  const { t } = useTranslation();
  const label = useKindLabel();
  const { definition, problemsAt } = useEditing();
  const { selected, select } = useSelection();
  const headingId = useId();
  const node = at(definition, path) as WorkflowNode;
  const title = t('workflows.editor.stepTitle', { n, kind: label('step', node.kind) });
  const current = samePath(selected, path);
  // The step's own fields: what it holds marks its own rows.
  const problems = problemsAt(pointer(path), true).length - nestedProblems(problemsAt, path, node);
  return (
    <div
      role="group"
      aria-labelledby={headingId}
      className="workflow-builder-step"
      data-selected={current || undefined}
    >
      <div className="workflow-editor-card-head">
        <Heading level={4 + depth * 2} id={headingId}>
          <Button
            variant="ghost"
            wrap
            className="workflow-builder-select"
            aria-current={current ? 'step' : undefined}
            onClick={() => {
              select(path);
            }}
          >
            {title}
          </Button>
        </Heading>
        {problems > 0 && (
          <Badge tone="danger" track="prose">
            {t('workflows.builder.hasProblems')}
          </Badge>
        )}
        <StepActions path={path} n={n} count={count} onMove={onMove} onRemove={onRemove} />
      </div>
      {children}
    </div>
  );
}

/** Move up, Move down, Move to branch and Remove of a step's row. */
function StepActions({
  path,
  n,
  count,
  onMove,
  onRemove,
}: {
  path: Path;
  n: number;
  count: number;
  onMove: (delta: -1 | 1) => void;
  onRemove: () => void;
}) {
  const { t } = useTranslation();
  const { definition, kinds } = useEditing();
  const { moveToBranch } = useSelection();
  return (
    <Toolbar>
      <Button
        variant="ghost"
        size="sm"
        data-move="up"
        disabled={n === 1}
        onClick={() => {
          onMove(-1);
        }}
      >
        {t('workflows.editor.moveUp')}
      </Button>
      <Button
        variant="ghost"
        size="sm"
        data-move="down"
        disabled={n === count}
        onClick={() => {
          onMove(1);
        }}
      >
        {t('workflows.editor.moveDown')}
      </Button>
      <Button
        variant="ghost"
        size="sm"
        disabled={targetsOf(definition, kinds, path).length === 0}
        onClick={() => {
          moveToBranch(path);
        }}
      >
        {t('workflows.builder.moveToBranch')}
      </Button>
      <Button variant="ghost" size="sm" onClick={onRemove}>
        {t('workflows.editor.removeStep')}
      </Button>
    </Toolbar>
  );
}

/** The problems of the steps a step holds, which their own rows mark. */
function nestedProblems(
  problemsAt: (pointer: string, below?: boolean) => string[],
  path: Path,
  node: WorkflowNode,
): number {
  return ['then', 'otherwise', 'recover', 'branches', 'do']
    .filter((f) => node[f] !== undefined)
    .reduce((sum, f) => sum + problemsAt(pointer([...path, f]), true).length, 0);
}
