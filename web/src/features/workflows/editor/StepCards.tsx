// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, FieldHint, Select, Stack, Toolbar } from '@data-insights-ai/ui';
import { type ReactNode, useEffect, useId, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { type Field, fieldsOf, kindOf } from './catalog';
import { useEditing } from './context';
import {
  type Path,
  type WorkflowNode,
  addStep,
  at,
  moveStep,
  pointer,
  referencesAt,
  removeStep,
} from './draft';
import { FieldControl, KeptValue } from './FieldControl';

// The trigger and the steps as cards in one column, each a form built
// from its kind's schema; a step's own lists of steps (a condition's
// branches, the steps that recover from its failure) stand indented
// under a heading, each a list of cards again (ADR 0037, "Authoring").

/** A heading of the editor, at most h6 however deep the steps nest. */
function Heading({ level, id, children }: { level: number; id?: string; children: ReactNode }) {
  const Tag = `h${String(Math.min(6, level))}` as 'h4';
  return (
    <Tag id={id} className="workflow-editor-heading">
      {children}
    </Tag>
  );
}

/** What a node's kind is called: a trigger's or a step's word, or the
 * kind's own name for one this release has no word for. */
export function useKindLabel() {
  const { t } = useTranslation();
  return (role: 'trigger' | 'step', kind: string) =>
    t(role === 'trigger' ? `workflows.triggerKind.${kind}` : `workflows.kind.${kind}`);
}

/** The node's fields, its own problems, what it holds that the catalog
 * does not describe (kept, shown as it is) and its lists of steps. */
function NodeBody({ path, role, depth }: { path: Path; role: 'trigger' | 'step'; depth: number }) {
  const { t } = useTranslation();
  const { kinds, definition, problemsAt } = useEditing();
  const node = at(definition, path) as WorkflowNode;
  const kind = kindOf(kinds, node.kind, role);
  const here = pointer(path);
  if (!kind) {
    return (
      <Stack gap={8}>
        <KeptValue label={t('workflows.editor.unknownKind', { kind: node.kind })} value={node} />
        <Problems texts={problemsAt(`${here}/kind`)} />
      </Stack>
    );
  }
  const fields = fieldsOf(kind);
  const named = new Set(['kind', ...fields.map((f) => f.name)]);
  const extra = Object.keys(node).filter((name) => !named.has(name));
  const references = role === 'trigger' ? [] : referencesAt(definition, kinds, path);
  const lists = fields.filter((f) => f.control === 'steps');
  return (
    <Stack gap={16}>
      <Problems texts={[...problemsAt(here), ...problemsAt(`${here}/kind`)]} />
      {fields
        .filter((f) => f.control !== 'steps')
        .map((f) => (
          <FieldControl key={f.name} field={f} path={[...path, f.name]} references={references} />
        ))}
      {extra.map((name) => (
        <Stack key={name} gap={8}>
          <KeptValue label={name} value={node[name]} />
          <Problems texts={problemsAt(`${here}/${name}`, true)} />
        </Stack>
      ))}
      <Branches path={path} node={node} lists={lists} depth={depth} />
    </Stack>
  );
}

function Problems({ texts }: { texts: string[] }) {
  const id = useId();
  if (texts.length === 0) return null;
  return (
    <FieldHint id={id} tone="error">
      {texts.join(' ')}
    </FieldHint>
  );
}

/** A key for each step that stays with it as it moves: its id, and its
 * place beside the id for an id that is missing or given twice (which
 * validateWorkflow marks). */
function stepKeys(steps: WorkflowNode[]): string[] {
  const ids = steps.map((s) => (typeof s.id === 'string' ? s.id : ''));
  return ids.map((id, i) =>
    id !== '' && ids.indexOf(id) === ids.lastIndexOf(id) ? id : `${id}#${String(i)}`,
  );
}

/**
 * A step's lists of steps, indented under their headings: the branches
 * ("Branch 1 of 2: If it holds"), and the steps that run when it fails,
 * shown once its onFailure says recover or it has them.
 */
function Branches({
  path,
  node,
  lists,
  depth,
}: {
  path: Path;
  node: WorkflowNode;
  lists: Field[];
  depth: number;
}) {
  const { t } = useTranslation();
  const { problemsAt } = useEditing();
  const branches = lists.filter((f) => f.name !== 'recover');
  const recovers = node.onFailure === 'recover' || node.recover !== undefined;
  const shown = lists.filter((f) => f.name !== 'recover' || recovers);
  return shown.map((f) => {
    const index = branches.indexOf(f);
    const name = t(`workflows.field.${f.name}`);
    const title =
      index < 0
        ? name
        : t('workflows.editor.branch', { n: index + 1, count: branches.length, name });
    return (
      <section key={f.name} className="workflow-editor-branch" aria-label={title}>
        <Heading level={5 + depth * 2}>{title}</Heading>
        <Problems texts={problemsAt(pointer([...path, f.name]))} />
        <StepList list={[...path, f.name]} depth={depth + 1} />
      </section>
    );
  });
}

/** The card of the workflow's trigger. */
export function TriggerCard() {
  const { t } = useTranslation();
  const label = useKindLabel();
  const { kinds, definition, change } = useEditing();
  const id = useId();
  const triggers = kinds.filter((k) => k.role === 'trigger');
  const current = definition.trigger.kind;
  return (
    <div className="workflow-editor-card">
      <Stack gap={16}>
        <Select
          id={id}
          label={t('workflows.editor.trigger')}
          value={current}
          hint={t(`workflows.triggerLine.${current}`, { defaultValue: '' })}
          onChange={(e) => {
            const kind = e.target.value;
            change((d) => ({ ...d, trigger: { kind } }));
          }}
        >
          {!triggers.some((k) => k.kind === current) && (
            <option value={current}>{label('trigger', current)}</option>
          )}
          {triggers.map((k) => (
            <option key={k.kind} value={k.kind}>
              {label('trigger', k.kind)}
            </option>
          ))}
        </Select>
        <NodeBody path={['trigger']} role="trigger" depth={0} />
      </Stack>
    </div>
  );
}

type Moved = { index: number; button: 'up' | 'down' } | null;

/**
 * A list of steps as cards in order, each moved with Move up and Move
 * down (no drag), and a step of an allowed kind added at its end. After
 * a move the focus stays on the moved step's button, and a status line
 * says where it went.
 */
export function StepList({ list, depth }: { list: Path; depth: number }) {
  const { t } = useTranslation();
  const label = useKindLabel();
  const { definition, change, announce } = useEditing();
  const steps = (at(definition, list) as WorkflowNode[] | undefined) ?? [];
  const keys = stepKeys(steps);
  const ref = useRef<HTMLOListElement>(null);
  // The move the next render shows; its effect hands the focus on once.
  const moved = useRef<Moved>(null);
  useEffect(() => {
    const m = moved.current;
    if (!m) return;
    moved.current = null;
    const card = ref.current?.children[m.index];
    const buttons = [m.button, m.button === 'up' ? 'down' : 'up'].map((b) =>
      card?.querySelector<HTMLButtonElement>(`[data-move="${b}"]`),
    );
    buttons.find((b) => b && !b.disabled)?.focus();
  });
  const move = (index: number, delta: -1 | 1) => {
    const step = steps[index];
    change((d) => moveStep(d, list, index, delta));
    moved.current = { index: index + delta, button: delta < 0 ? 'up' : 'down' };
    if (step)
      announce(
        t('workflows.editor.moved', { kind: label('step', step.kind), n: index + delta + 1 }),
      );
  };
  return (
    <Stack gap={12}>
      {steps.length > 0 && (
        <ol ref={ref} className="workflow-editor-steps" data-depth={depth}>
          {steps.map((step, i) => (
            <li key={keys[i]}>
              <StepCard
                path={[...list, i]}
                n={i + 1}
                count={steps.length}
                depth={depth}
                onMove={(delta) => {
                  move(i, delta);
                }}
                onRemove={() => {
                  change((d) => removeStep(d, list, i));
                  announce(t('workflows.editor.removed', { kind: label('step', step.kind) }));
                }}
              />
            </li>
          ))}
        </ol>
      )}
      <AddStep list={list} />
    </Stack>
  );
}

function StepCard({
  path,
  n,
  count,
  depth,
  onMove,
  onRemove,
}: {
  path: Path;
  n: number;
  count: number;
  depth: number;
  onMove: (delta: -1 | 1) => void;
  onRemove: () => void;
}) {
  const { t } = useTranslation();
  const label = useKindLabel();
  const { definition } = useEditing();
  const headingId = useId();
  const node = at(definition, path) as WorkflowNode;
  return (
    <div role="group" aria-labelledby={headingId} className="workflow-editor-card">
      <Stack gap={16}>
        <div className="workflow-editor-card-head">
          <Heading level={4 + depth * 2} id={headingId}>
            {t('workflows.editor.stepTitle', { n, kind: label('step', node.kind) })}
          </Heading>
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
            <Button variant="ghost" size="sm" onClick={onRemove}>
              {t('workflows.editor.removeStep')}
            </Button>
          </Toolbar>
        </div>
        <NodeBody path={path} role="step" depth={depth} />
      </Stack>
    </div>
  );
}

/** A new step at the end of the list, of a kind the policy allows. */
function AddStep({ list }: { list: Path }) {
  const { t } = useTranslation();
  const label = useKindLabel();
  const { kinds, stepKinds, definition, change, announce } = useEditing();
  const id = useId();
  const count = ((at(definition, list) as unknown[] | undefined) ?? []).length;
  const offered = kinds.filter(
    (k) => k.role === 'step' && (stepKinds === undefined || stepKinds.includes(k.kind)),
  );
  const [kind, setKind] = useState('');
  const chosen = offered.some((k) => k.kind === kind) ? kind : (offered[0]?.kind ?? '');
  if (offered.length === 0) return null;
  return (
    <div className="workflow-editor-add">
      <Select
        id={id}
        label={t('workflows.editor.newStepKind')}
        value={chosen}
        hint={t(`workflows.kindLine.${chosen}`, { defaultValue: '' })}
        onChange={(e) => {
          setKind(e.target.value);
        }}
      >
        {offered.map((k) => (
          <option key={k.kind} value={k.kind}>
            {label('step', k.kind)}
          </option>
        ))}
      </Select>
      <Button
        variant="secondary"
        onClick={() => {
          change((d) => addStep(d, list, chosen));
          announce(t('workflows.editor.added', { n: count + 1, kind: label('step', chosen) }));
        }}
      >
        {t('workflows.editor.addStep')}
      </Button>
    </div>
  );
}
