// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Badge, Fact, FactList, Section, Stack } from '@data-insights-ai/ui';
import type { ComponentType } from 'react';
import { useTranslation } from 'react-i18next';

import { type Field, fieldsOf, holdsSteps, kindOf } from '../catalog';
import { useEditing } from '../context';
import { type Path, type WorkflowNode, at, pointer, stepsOf } from '../draft';
import {
  Agent,
  Connector,
  FilledDataSet,
  NamingText,
  People,
  Person,
  Place,
  StartedWorkflow,
} from './Named';
import { useKindLabel } from '../StepForm';

/**
 * The trigger and every step, at any depth, with all their fields set, to
 * read before a proposed workflow is enabled: whom and what each reaches
 * by name, and every text and address as it is written, never as a link.
 * `foreign` are the fields (JSON pointers) that hold what the reader did
 * not write; each is marked, the workflow's channel at every place it
 * stands in for.
 */
export function StepFacts({ foreign }: { foreign: readonly string[] }) {
  const { t } = useTranslation();
  const label = useKindLabel();
  const { definition, kinds } = useEditing();
  const steps = stepsOf(definition, kinds);
  // Read from the top: a step before those it holds, which follow it.
  steps.sort(inOrder);
  return (
    <Stack gap={16}>
      <NodeFacts
        path={['trigger']}
        role="trigger"
        title={t('workflows.draft.trigger', { kind: label('trigger', definition.trigger.kind) })}
        foreign={foreign}
      />
      {steps.map((path, i) => (
        <NodeFacts
          within={holderOf(path, steps)}
          key={pointer(path)}
          path={path}
          role="step"
          title={t('workflows.draft.step', {
            n: i + 1,
            kind: label('step', (at(definition, path) as WorkflowNode).kind),
          })}
          foreign={foreign}
        />
      ))}
    </Stack>
  );
}

/** Two paths in the order a definition is read. */
function inOrder(a: Path, b: Path): number {
  for (let i = 0; i < Math.min(a.length, b.length); i++) {
    const [x, y] = [a[i] ?? '', b[i] ?? ''];
    if (x === y) continue;
    return typeof x === 'number' && typeof y === 'number'
      ? x - y
      : String(x).localeCompare(String(y));
  }
  return a.length - b.length;
}

/** Where the step at `path` stands inside another: that step's number and
 * which of its lists of steps. */
function holderOf(path: Path, steps: readonly Path[]) {
  const holds = steps.filter((p) => p.length < path.length && p.every((key, i) => key === path[i]));
  const nearest = holds.at(-1);
  return nearest && { n: steps.indexOf(nearest) + 1, field: String(path[nearest.length]) };
}

/** One node's fields that are set, those the catalog does not know too. */
function NodeFacts({
  path,
  role,
  title,
  within,
  foreign,
}: {
  path: Path;
  role: 'trigger' | 'step';
  title: string;
  within?: { n: number; field: string } | undefined;
  foreign: readonly string[];
}) {
  const { t } = useTranslation();
  const { definition, kinds, home } = useEditing();
  const node = at(definition, path) as WorkflowNode;
  const kind = kindOf(kinds, node.kind, role);
  const fields = kind ? fieldsOf(kind) : [];
  const known = new Set(['id', 'kind', ...fields.map((f) => f.name)]);
  const set = [
    ...fields.filter((f) => f.name !== 'id' && !holdsSteps(f) && node[f.name] !== undefined),
    ...Object.keys(node)
      .filter((name) => !known.has(name))
      .map((name): Field => ({ name, control: 'unknown', required: false, schema: {} })),
  ];
  const marked = (name: string) => {
    const here = pointer([...path, name]);
    return foreign.some((p) => p === here || p.startsWith(`${here}/`));
  };
  // Without a place it acts or listens in the workflow's own channel, but
  // for a document it was given, which lies in a place of its own.
  const own =
    node.place === undefined &&
    node.document === undefined &&
    fields.some((f) => f.name === 'place')
      ? home.channelId
      : undefined;
  return (
    <Section title={title} heading={3}>
      {within && (
        <p>
          {t('workflows.draft.within', {
            n: within.n,
            part: t(`workflows.field.${within.field}`),
          })}
        </p>
      )}
      {(set.length > 0 || own) && (
        <FactList>
          {own && (
            <Fact label={t('workflows.field.place')} wide>
              <Place id={own} /> ({t('workflows.draft.ownChannel')}){' '}
              {foreign.includes('/channelId') && (
                <Badge tone="warn">{t('workflows.draft.notYours')}</Badge>
              )}
            </Fact>
          )}
          {set.map((f) => (
            <Fact key={f.name} label={t(`workflows.field.${f.name}`)} wide>
              <Value field={f} value={node[f.name]} />{' '}
              {marked(f.name) && <Badge tone="warn">{t('workflows.draft.notYours')}</Badge>}
            </Fact>
          ))}
        </FactList>
      )}
    </Section>
  );
}

/** What shows the target of a field by its name. */
const named: Partial<Record<Field['control'], ComponentType<{ id: string }>>> = {
  place: Place,
  agent: Agent,
  connector: Connector,
  person: Person,
  workflow: StartedWorkflow,
  dataSet: FilledDataSet,
};

/** A field's value to read: a target by name, anything else as written. */
function Value({ field, value }: { field: Field; value: unknown }) {
  const { t } = useTranslation();
  const id = typeof value === 'string' && !value.startsWith('{{') ? value : undefined;
  const Named = id === undefined ? undefined : named[field.control];
  if (id !== undefined && Named) return <Named id={id} />;
  if (field.control === 'people' && Array.isArray(value)) return <People ids={value.map(String)} />;
  if (field.control === 'choice' && typeof value === 'string')
    return <>{t(`workflows.choice.${field.name}.${value}`, { defaultValue: value })}</>;
  return (
    <span className="workflow-fact-text">
      <NamingText text={written(value)} />
    </span>
  );
}

/** A value as text: a list by its items, an object by its members. */
function written(value: unknown): string {
  if (Array.isArray(value)) return value.map(written).join(', ');
  if (value !== null && typeof value === 'object')
    return Object.entries(value)
      .map(([name, v]) => `${name}: ${written(v)}`)
      .join('\n');
  return String(value);
}
