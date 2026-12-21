// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button } from '@data-insights-ai/ui';
import { useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';

import {
  type Path,
  type WorkflowNode,
  Heading,
  Problems,
  at,
  listsOf,
  moveStep,
  pointer,
  removeStep,
  useEditing,
  useKindLabel,
} from '../editor';
import { afterRemoval, afterSwap, useSelection } from './selection';
import { StepRow } from './StepRow';

// The builder's list (docs/explanation/workflows.md, "Authoring"): "When" and "Then" in
// reading order, a step's own lists indented under their headings
// ("Branch 2 of 3"), and "Add step" at each drop point. It is the
// definition the graph beside it draws, and the phone's only view.

/** A key for each step that stays with it as it moves: its id, and its
 * place beside the id for an id that is missing or given twice (which
 * validateWorkflow marks). */
function stepKeys(steps: WorkflowNode[]): string[] {
  const ids = steps.map((s) => (typeof s.id === 'string' ? s.id : ''));
  return ids.map((id, i) =>
    id !== '' && ids.indexOf(id) === ids.lastIndexOf(id) ? id : `${id}#${String(i)}`,
  );
}

type Moved = { index: number; button: 'up' | 'down' } | null;

/** A drop point: a new step goes in at `index` of the list. */
function DropPoint({ list, index, count }: { list: Path; index: number; count: number }) {
  const { t } = useTranslation();
  const { addAt } = useSelection();
  const { stepKinds } = useEditing();
  if (stepKinds?.length === 0) return null;
  const name =
    index === count
      ? t('workflows.builder.addAtEnd')
      : t('workflows.builder.addBefore', { n: index + 1 });
  return (
    <div className="workflow-builder-drop">
      <Button
        variant="ghost"
        size="sm"
        aria-label={name}
        onClick={() => {
          addAt(list, index);
        }}
      >
        {t('workflows.editor.addStep')}
      </Button>
    </div>
  );
}

/**
 * A list of steps in order, a drop point before each and at its end.
 * Move up and Move down keep the focus on the moved step's button, and a
 * status line says where it went; the selection moves with the step.
 */
export function StepList({ list, depth }: { list: Path; depth: number }) {
  const { t } = useTranslation();
  const label = useKindLabel();
  const { definition, change, announce } = useEditing();
  const { selected, follow } = useSelection();
  const steps = (at(definition, list) as WorkflowNode[] | undefined) ?? [];
  const keys = stepKeys(steps);
  const ref = useRef<HTMLOListElement>(null);
  // The move the next render shows; its effect hands the focus on once.
  const moved = useRef<Moved>(null);
  useEffect(() => {
    const m = moved.current;
    if (!m) return;
    moved.current = null;
    const row = ref.current?.children[m.index];
    const buttons = [m.button, m.button === 'up' ? 'down' : 'up'].map((b) =>
      row?.querySelector<HTMLButtonElement>(`[data-move="${b}"]`),
    );
    buttons.find((b) => b && !b.disabled)?.focus();
  });
  const move = (index: number, delta: -1 | 1) => {
    const step = steps[index];
    change((d) => moveStep(d, list, index, delta));
    follow(afterSwap(selected, list, index, index + delta));
    moved.current = { index: index + delta, button: delta < 0 ? 'up' : 'down' };
    if (step)
      announce(
        t('workflows.editor.moved', { kind: label('step', step.kind), n: index + delta + 1 }),
      );
  };
  return (
    <div className="workflow-builder-list" data-depth={depth}>
      {steps.length > 0 && (
        <ol ref={ref} className="workflow-editor-steps">
          {steps.map((step, i) => (
            <li key={keys[i]}>
              <DropPoint list={list} index={i} count={steps.length} />
              <StepRow
                path={[...list, i]}
                n={i + 1}
                count={steps.length}
                depth={depth}
                onMove={(delta) => {
                  move(i, delta);
                }}
                onRemove={() => {
                  change((d) => removeStep(d, list, i));
                  follow(afterRemoval(selected, list, i));
                  announce(t('workflows.editor.removed', { kind: label('step', step.kind) }));
                }}
              >
                <Lists path={[...list, i]} node={step} depth={depth} />
              </StepRow>
            </li>
          ))}
        </ol>
      )}
      <DropPoint list={list} index={steps.length} count={steps.length} />
    </div>
  );
}

/** The title of a step's list: a parallel step's "Branch 1 of 3", a
 * condition's "Branch 1 of 2: If it holds", or the field's name of the
 * steps that recover. The list and the graph name it alike. */
export function useListTitle() {
  const { t } = useTranslation();
  const { kinds } = useEditing();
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
    if (index < 0) return name;
    return t('workflows.editor.branch', { n: index + 1, count: branches.length, name });
  };
}

/** A step's lists of steps, indented under their headings: a condition's
 * branches, a parallel step's (added and removed in its form), and the
 * steps that run when it fails. */
function Lists({ path, node, depth }: { path: Path; node: WorkflowNode; depth: number }) {
  const { kinds, problemsAt } = useEditing();
  const title = useListTitle();
  return listsOf(node, kinds).flatMap((f) => {
    if (f.control !== 'branches')
      return [
        <Branch key={f.name} title={title(node, f.name)} list={[...path, f.name]} depth={depth} />,
      ];
    const all = (node.branches as unknown[] | undefined) ?? [];
    return [
      <Problems key={f.name} texts={problemsAt(pointer([...path, f.name]))} />,
      ...all.map((_, b) => (
        <Branch
          key={`${f.name}.${String(b)}`}
          title={title(node, f.name, b)}
          list={[...path, f.name, b, 'steps']}
          depth={depth}
        />
      )),
    ];
  });
}

function Branch({ title, list, depth }: { title: string; list: Path; depth: number }) {
  const { problemsAt } = useEditing();
  return (
    <section className="workflow-editor-branch" aria-label={title}>
      <div className="workflow-editor-card-head">
        <Heading level={5 + depth * 2}>{title}</Heading>
      </div>
      <Problems texts={problemsAt(pointer(list))} />
      <StepList list={list} depth={depth + 1} />
    </section>
  );
}
