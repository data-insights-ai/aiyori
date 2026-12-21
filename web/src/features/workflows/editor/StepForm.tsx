// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { FieldHint, Select, Stack } from '@data-insights-ai/ui';
import { type ReactNode, useId } from 'react';
import { useTranslation } from 'react-i18next';

import { fieldsOf, kindOf, offeredIn } from './catalog';
import { useEditing } from './context';
import { type Path, type WorkflowNode, at, pointer, referencesAt } from './draft';
import { FieldControl, KeptValue } from './FieldControl';
import './editor.css';

// The form of the trigger or of one step, built from its kind's schema.
// A step's own lists of steps (a condition's branches, a parallel step's
// branches, the steps that recover from its failure) are not fields of
// its form: the builder's list and graph show them (docs/explanation/workflows.md,
// "Authoring"). A parallel step's form adds and removes its branches.

/** What a node's kind is called: a trigger's or a step's word, or the
 * kind's own name for one this release has no word for. */
export function useKindLabel() {
  const { t } = useTranslation();
  return (role: 'trigger' | 'step', kind: string) =>
    t(role === 'trigger' ? `workflows.triggerKind.${kind}` : `workflows.kind.${kind}`);
}

/** The node's fields, its own problems and what it holds that the
 * catalog does not describe (kept, shown as it is). */
export function StepForm({ path, role }: { path: Path; role: 'trigger' | 'step' }) {
  const { t } = useTranslation();
  const { kinds, definition, problemsAt, personal, workspace } = useEditing();
  const node = at(definition, path) as WorkflowNode | undefined;
  if (!node) return null;
  const kind = kindOf(kinds, node.kind, role);
  const here = pointer(path);
  const scope = personal ? 'person' : workspace ? 'workspace' : 'channel';
  if (!kind) {
    return (
      <Stack gap={8}>
        <KeptValue label={t('workflows.editor.unknownKind', { kind: node.kind })} value={node} />
        <Problems texts={problemsAt(`${here}/kind`)} />
      </Stack>
    );
  }
  const fields = fieldsOf(kind).filter((f) => offeredIn(f, scope));
  const named = new Set(['kind', ...fields.map((f) => f.name)]);
  const extra = Object.keys(node).filter((name) => !named.has(name));
  const references = role === 'trigger' ? [] : referencesAt(definition, kinds, path);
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
    </Stack>
  );
}

/** Problems that belong to no one field, in the danger tone. */
export function Problems({ texts }: { texts: string[] }) {
  const id = useId();
  if (texts.length === 0) return null;
  return (
    <FieldHint id={id} tone="error">
      {texts.join(' ')}
    </FieldHint>
  );
}

/** The form of the workflow's trigger: its kind, then its fields. */
export function TriggerForm() {
  const { t } = useTranslation();
  const label = useKindLabel();
  const { kinds, definition, change } = useEditing();
  const id = useId();
  const triggers = kinds.filter((k) => k.role === 'trigger');
  const current = definition.trigger.kind;
  return (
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
      <StepForm path={['trigger']} role="trigger" />
    </Stack>
  );
}

/** A heading of the builder, at most h6 however deep the steps nest. */
export function Heading({
  level,
  id,
  children,
}: {
  level: number;
  id?: string;
  children: ReactNode;
}) {
  const Tag = `h${String(Math.min(6, level))}` as 'h4';
  return (
    <Tag id={id} className="workflow-editor-heading">
      {children}
    </Tag>
  );
}
