// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Checkbox,
  CodeBlock,
  ComboBox,
  FieldHint,
  Select,
  Stack,
  TextField,
  TimeField,
} from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { regional } from '../../../i18n/regional';
import type { Field } from './catalog';
import { type FieldProps, useEditing } from './context';
import { type Path, type Reference, at, pointer, setAt } from './draft';
import { BranchesField, ComparisonsField, LabelsField, ListField } from './ListFields';
import { PairsField } from './PairsField';
import {
  AgentField,
  CellsField,
  ConnectorField,
  DataSetField,
  GivenField,
  PeopleField,
  PlaceField,
  WorkflowField,
} from './target';
import { ReferenceText } from './TextValue';

/** What a field shows: its label, its hint and what validateWorkflow
 * found wrong with it. A field this release has no text for shows its
 * name and the catalog's description; a kind may have its own hint for a
 * field others have too. */
export function useFieldText(field: Field, path: Path) {
  const { t, i18n } = useTranslation();
  const { definition, problemsAt } = useEditing();
  const known = i18n.exists(`workflows.field.${field.name}`);
  const { kind = '' } = (at(definition, path.slice(0, -1)) ?? {}) as { kind?: string };
  const ofKind = `workflows.kindFieldHint.${kind}.${field.name}`;
  const hintKey = i18n.exists(ofKind) ? ofKind : `workflows.fieldHint.${field.name}`;
  const hint = i18n.exists(hintKey) ? t(hintKey) : known ? '' : (field.schema.description ?? '');
  const problems = problemsAt(pointer(path), field.control !== 'steps');
  return {
    label: t(`workflows.field.${field.name}`),
    ...(problems.length > 0
      ? { hint: problems.join(' '), hintTone: 'error' as const }
      : { hint, hintTone: 'neutral' as const }),
  };
}

/** A field of a trigger or step as the control its type calls for. */
export function FieldControl({
  field,
  path,
  references,
}: {
  field: Field;
  path: Path;
  references: Reference[];
}) {
  const { definition, change } = useEditing();
  const id = useId();
  const text = useFieldText(field, path);
  const props: FieldProps = {
    id,
    field,
    path,
    value: at(definition, path),
    set: (v) => {
      change((d) => setAt(d, path, v === '' ? undefined : v));
    },
    text,
    references,
  };
  const Control = controls[field.control];
  return <Control {...props} />;
}

const asString = (v: unknown) => (typeof v === 'string' ? v : '');

function PlainText({ id, field, value, set, text }: FieldProps) {
  const machine = field.control !== 'text' || field.name === 'id';
  return (
    <TextField
      id={id}
      {...text}
      mono={machine}
      required={field.required}
      value={asString(value)}
      maxLength={field.schema.maxLength}
      onChange={(e) => {
        set(e.target.value);
      }}
    />
  );
}

/** A text of more than a line, where a value of the trigger or an earlier
 * step goes between double braces; a short one is a plain field. */
function TextControl(props: FieldProps) {
  if ((props.field.schema.maxLength ?? 0) <= 100 || props.field.name === 'id')
    return <PlainText {...props} />;
  return <ReferenceText {...props} />;
}

function NumberControl({ id, field, value, set, text }: FieldProps) {
  const { t } = useTranslation();
  const { minimum: lo, maximum: hi } = field.schema;
  const range =
    lo !== undefined && hi !== undefined ? t('workflows.editor.between', { lo, hi }) : '';
  return (
    <TextField
      id={id}
      {...text}
      hint={text.hint || range}
      type="number"
      inputMode="numeric"
      required={field.required}
      min={lo}
      max={hi}
      value={typeof value === 'number' ? String(value) : ''}
      onChange={(e) => {
        const n = e.target.valueAsNumber;
        set(Number.isNaN(n) ? undefined : n);
      }}
    />
  );
}

function BooleanControl({ id, value, set, text }: FieldProps) {
  return (
    <Stack gap={8}>
      <Checkbox
        id={id}
        label={text.label}
        checked={value === true}
        aria-describedby={text.hint ? `${id}-hint` : undefined}
        onChange={(e) => {
          set(e.target.checked ? true : undefined);
        }}
      />
      <FieldHint id={`${id}-hint`} tone={text.hintTone}>
        {text.hint}
      </FieldHint>
    </Stack>
  );
}

/** One of the field's values; one that is not needed may be left to its
 * default. */
function ChoiceControl({ id, field, value, set, text }: FieldProps) {
  const { t } = useTranslation();
  return (
    <Select
      id={id}
      {...text}
      required={field.required}
      value={asString(value)}
      onChange={(e) => {
        set(e.target.value);
      }}
    >
      <option value="">
        {t(field.required ? 'workflows.editor.choose' : 'workflows.editor.default')}
      </option>
      {(field.schema.enum ?? []).map((v) => (
        <option key={v} value={v}>
          {t(`workflows.choice.${field.name}.${v}`)}
        </option>
      ))}
    </Select>
  );
}

function TimeControl({ id, field, value, set, text }: FieldProps) {
  const { i18n } = useTranslation();
  return (
    <TimeField
      id={id}
      {...text}
      locale={regional(i18n.language)}
      required={field.required}
      value={asString(value)}
      onChange={set}
    />
  );
}

const zones =
  typeof Intl.supportedValuesOf === 'function' ? Intl.supportedValuesOf('timeZone') : [];

/** An IANA time zone, found by typing part of its name. */
function TimeZoneControl({ id, field, value, set, text }: FieldProps) {
  const { t } = useTranslation();
  const [typed, setTyped] = useState<string | null>(null);
  const shown = typed ?? asString(value);
  const query = shown.toLowerCase();
  const suggestions = zones
    .filter((z) => z.toLowerCase().includes(query))
    .slice(0, 20)
    .map((z) => ({ value: z, label: z.replaceAll('_', ' ') }));
  return (
    <ComboBox
      id={id}
      {...text}
      required={field.required}
      value={shown}
      onValueChange={(next) => {
        setTyped(next);
        set(next);
      }}
      suggestions={suggestions}
      toggleLabel={t('workflows.editor.showZones')}
      emptyLabel={t('workflows.editor.noZone')}
      autoComplete="off"
    />
  );
}

/** A value of a type this release cannot edit: shown as it is, and kept. */
export function KeptValue({ label, value }: { label: string; value: unknown }) {
  const { t } = useTranslation();
  return (
    <Stack gap={8}>
      <CodeBlock label={label}>{JSON.stringify(value ?? null, null, 2)}</CodeBlock>
      <p className="workflow-editor-note">{t('workflows.editor.kept')}</p>
    </Stack>
  );
}

function UnknownControl({ value, text }: FieldProps) {
  return <KeptValue label={text.label} value={value} />;
}

const controls: Record<Field['control'], (p: FieldProps) => React.JSX.Element | null> = {
  text: TextControl,
  pattern: PlainText,
  command: PlainText,
  number: NumberControl,
  boolean: BooleanControl,
  choice: ChoiceControl,
  timeOfDay: TimeControl,
  timeZone: TimeZoneControl,
  times: ListField,
  weekdays: ListField,
  words: ListField,
  labels: LabelsField,
  comparisons: ComparisonsField,
  place: PlaceField,
  person: PeopleField,
  people: PeopleField,
  agent: AgentField,
  url: PlainText,
  fields: PairsField,
  dataSet: DataSetField,
  cells: CellsField,
  // A step's lists are the builder's list, not its form.
  steps: () => null,
  branches: BranchesField,
  message: GivenField,
  entry: GivenField,
  document: GivenField,
  workflow: WorkflowField,
  connector: ConnectorField,
  unknown: UnknownControl,
};
