// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Badge, Fact, FactList, Section, Stack } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { useAssistants } from '../../assistant';
import { useChannel, useTitle } from '../../chat';
import { useConnectorServers } from '../../connectors';
import { useMe } from '../../identity';
import { usePersonLookup } from '../../people/directory';
import { type Field, fieldsOf, holdsSteps, kindOf } from './catalog';
import { useEditing } from './context';
import { type Path, type WorkflowNode, at, pointer, stepLists } from './draft';
import { useKindLabel } from './StepForm';

/**
 * The trigger and every step, at any depth, with all their fields set, to
 * read before a proposed workflow is enabled: whom and what each reaches
 * by name, and every text and address as it is written, never as a link.
 * `foreign` are the fields (JSON pointers) that hold what the reader did
 * not write; each is marked.
 */
export function StepFacts({ foreign }: { foreign: readonly string[] }) {
  const { t } = useTranslation();
  const label = useKindLabel();
  const { definition, kinds } = useEditing();
  const steps = stepLists(definition, kinds).flatMap(({ list }) =>
    ((at(definition, list) as WorkflowNode[] | undefined) ?? []).map((_, i): Path => [...list, i]),
  );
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

/** One node's fields that are set, those the catalog does not know too. */
function NodeFacts({
  path,
  role,
  title,
  foreign,
}: {
  path: Path;
  role: 'trigger' | 'step';
  title: string;
  foreign: readonly string[];
}) {
  const { t } = useTranslation();
  const { definition, kinds } = useEditing();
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
  return (
    <Section title={title} heading={3}>
      {set.length > 0 && (
        <FactList>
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

/** A field's value to read: a target by name, anything else as written. */
function Value({ field, value }: { field: Field; value: unknown }) {
  const { t } = useTranslation();
  const id = typeof value === 'string' && !value.startsWith('{{') ? value : undefined;
  if (id !== undefined && field.control === 'place') return <Place id={id} />;
  if (id !== undefined && field.control === 'agent') return <Agent id={id} />;
  if (id !== undefined && field.control === 'connector') return <Connector id={id} />;
  if (id !== undefined && field.control === 'person') return <People ids={[id]} />;
  if (field.control === 'people' && Array.isArray(value)) return <People ids={value.map(String)} />;
  if (field.control === 'choice' && typeof value === 'string')
    return <>{t(`workflows.choice.${field.name}.${value}`, { defaultValue: value })}</>;
  return <span className="workflow-fact-text">{written(value)}</span>;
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

function Place({ id }: { id: string }) {
  const channel = useChannel(id).data;
  const title = useTitle();
  const me = useMe().data?.id ?? '';
  return <>{channel ? title(channel, me) : id}</>;
}

function Agent({ id }: { id: string }) {
  const agents = useAssistants();
  return <>{agents.data?.find((a) => a.id === id)?.displayName ?? id}</>;
}

function Connector({ id }: { id: string }) {
  const servers = useConnectorServers();
  return <>{servers.data?.find((s) => s.id === id)?.title ?? id}</>;
}

function People({ ids }: { ids: readonly string[] }) {
  const lookup = usePersonLookup();
  return <>{ids.map((id) => lookup(id)?.displayName ?? id).join(', ')}</>;
}
