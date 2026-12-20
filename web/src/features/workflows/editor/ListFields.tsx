// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  FieldHint,
  FieldLabel,
  MultiComboBox,
  Select,
  Stack,
  TextField,
  Toolbar,
} from '@data-insights-ai/ui';
import { type ReactNode, useId } from 'react';
import { useTranslation } from 'react-i18next';

import { type FieldProps, useEditing } from './context';
import { useReferenceLabel } from './TextValue';

const strings = (v: unknown): string[] =>
  Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string') : [];

/** An empty list is left out, as a field that is not set. */
const listOrNothing = (items: unknown[]) => (items.length === 0 ? undefined : items);

const timeOfDay = /^([01][0-9]|2[0-3]):[0-5][0-9]$/;

/**
 * A list of words, times or weekdays in one field: typed and turned into
 * entries (words, times as HH:MM), or chosen from the field's values
 * (weekdays, any list whose items the catalog enumerates).
 */
export function ListField({ id, field, value, set, text }: FieldProps) {
  const { t } = useTranslation();
  const values = field.schema.items?.enum;
  const times = field.control === 'times';
  return (
    <MultiComboBox
      id={id}
      {...text}
      required={field.required}
      values={strings(value)}
      onChange={(next) => {
        set(listOrNothing(next));
      }}
      {...(values
        ? {
            options: values.map((v) => ({
              value: v,
              label: t(`workflows.choice.${field.name}.${v}`),
            })),
            toggleLabel: t('workflows.editor.showValues', { name: text.label }),
          }
        : {
            freeEntry: true,
            maxLength: field.schema.items?.maxLength ?? 50,
            ...(times
              ? {
                  validate: (v: string) => timeOfDay.test(v),
                  invalidLabel: t('workflows.editor.notATime'),
                }
              : {}),
          })}
      removeLabel={(name) => t('workflows.editor.removeEntry', { name })}
    />
  );
}

/** Labels that may hold spaces, such as an ask's buttons: one field per
 * label, each with its Remove, and Add for another while there is room. */
export function LabelsField({ id, field, value, set, text }: FieldProps) {
  const { t } = useTranslation();
  const items = strings(value);
  const room = items.length < (field.schema.maxItems ?? 20);
  const shown = items.length === 0 ? [''] : items;
  return (
    <FieldGroup id={id} field={field} text={text} gap={8}>
      {shown.map((item, i) => (
        <div key={i} className="workflow-editor-row">
          <TextField
            id={`${id}-${String(i)}`}
            label={t('workflows.editor.item', { name: text.label, n: i + 1 })}
            hideLabel
            required={field.required}
            // The group's problem marks each label as invalid; its text
            // is the one line under the group.
            hintTone={text.hintTone}
            value={item}
            maxLength={field.schema.items?.maxLength}
            onChange={(e) => {
              // An emptied label stays, marked, until it is removed:
              // dropping it would take the field away under the caret.
              const next = shown.map((x, j) => (j === i ? e.target.value : x));
              set(next.every((x) => x === '') ? undefined : next);
            }}
          />
          {items.length > 0 && (
            <Button
              variant="ghost"
              aria-label={t('workflows.editor.removeItem', { name: item || text.label })}
              onClick={() => {
                set(listOrNothing(items.filter((_, j) => j !== i)));
              }}
            >
              {t('workflows.editor.remove')}
            </Button>
          )}
        </div>
      ))}
      {room && items.length > 0 && (
        <Toolbar>
          <Button
            variant="secondary"
            size="sm"
            onClick={() => {
              set([...items, t('workflows.editor.newLabel', { n: items.length + 1 })]);
            }}
          >
            {t('workflows.editor.addItem', { name: text.label })}
          </Button>
        </Toolbar>
      )}
    </FieldGroup>
  );
}

/** A parallel step's branches, each named by its place ("Branch 2 of 3"):
 * one is removed while more than two remain, one more added up to the
 * policy's limit, and a status line says so. Their steps are the
 * builder's list and its graph, not this form. */
export function BranchesField({ id, field, value, set, text }: FieldProps) {
  const { t } = useTranslation();
  const { announce, maxBranches } = useEditing();
  const all = Array.isArray(value) ? (value as unknown[]) : [];
  const max = maxBranches ?? field.schema.maxItems ?? 2;
  return (
    <FieldGroup id={id} field={field} text={text} gap={8}>
      {all.map((_, b) => (
        <div key={b} className="workflow-editor-row">
          <span>{t('workflows.builder.branchOf', { n: b + 1, count: all.length })}</span>
          {all.length > 2 && (
            <Button
              variant="ghost"
              onClick={() => {
                set(all.filter((_, i) => i !== b));
                announce(t('workflows.builder.branchRemoved', { n: b + 1 }));
              }}
            >
              {t('workflows.builder.removeBranch', { n: b + 1 })}
            </Button>
          )}
        </div>
      ))}
      {all.length < max && (
        <Toolbar>
          <Button
            variant="secondary"
            size="sm"
            onClick={() => {
              set([...all, { steps: [] }]);
              announce(t('workflows.builder.branchAdded', { n: all.length + 1 }));
            }}
          >
            {t('workflows.builder.addBranch')}
          </Button>
        </Toolbar>
      )}
    </FieldGroup>
  );
}

/** A field of several controls, named as every field is: its label row
 * with the required mark, the controls, and the one line under them. */
export function FieldGroup({
  id,
  field,
  text,
  gap,
  children,
}: Pick<FieldProps, 'id' | 'field' | 'text'> & { gap: 8 | 12; children: ReactNode }) {
  return (
    <fieldset
      className="workflow-editor-group"
      aria-labelledby={`${id}-label`}
      aria-describedby={`${id}-hint`}
    >
      <FieldLabel id={`${id}-label`} label={text.label} required={field.required} />
      <Stack gap={gap}>
        {children}
        <FieldHint id={`${id}-hint`} tone={text.hintTone}>
          {text.hint}
        </FieldHint>
      </Stack>
    </fieldset>
  );
}

interface Comparison {
  value?: string;
  op?: string;
  operand?: string;
}

/**
 * A condition's comparisons: each a value of the trigger or an earlier
 * step, chosen from those (it writes {{…}}), how it compares, and with
 * what, but for "is empty".
 */
export function ComparisonsField({ id, field, value, set, text, references }: FieldProps) {
  const { t } = useTranslation();
  const label = useReferenceLabel();
  const items = Array.isArray(value) ? (value as Comparison[]) : [];
  const ops = field.schema.items?.properties?.op?.enum ?? [
    'equals',
    'contains',
    'greater',
    'empty',
  ];
  const put = (i: number, c: Comparison) => {
    set(items.map((x, j) => (j === i ? c : x)));
  };
  return (
    <FieldGroup id={id} field={field} text={text} gap={12}>
      {items.map((c, i) => (
        <Comparing
          key={i}
          id={`${id}-${String(i)}`}
          n={i + 1}
          comparison={c}
          ops={ops}
          references={references.map((r) => ({ value: `{{${r.ref}}}`, label: label(r) }))}
          onChange={(next) => {
            put(i, next);
          }}
          onRemove={() => {
            set(listOrNothing(items.filter((_, j) => j !== i)));
          }}
        />
      ))}
      <Toolbar>
        <Button
          variant="secondary"
          size="sm"
          disabled={items.length >= (field.schema.maxItems ?? 10)}
          onClick={() => {
            set([...items, { value: '', op: 'equals', operand: '' }]);
          }}
        >
          {t('workflows.editor.addComparison')}
        </Button>
      </Toolbar>
    </FieldGroup>
  );
}

function Comparing({
  id,
  n,
  comparison: c,
  ops,
  references,
  onChange,
  onRemove,
}: {
  id: string;
  n: number;
  comparison: Comparison;
  ops: string[];
  references: { value: string; label: string }[];
  onChange: (c: Comparison) => void;
  onRemove: () => void;
}) {
  const { t } = useTranslation();
  const listId = useId();
  const known = references.some((r) => r.value === c.value);
  return (
    <div role="group" aria-labelledby={listId} className="workflow-editor-comparison">
      <span id={listId} className="workflow-editor-subhead">
        {t('workflows.editor.comparison', { n })}
      </span>
      <Select
        id={`${id}-value`}
        label={t('workflows.editor.compareValue')}
        required
        value={c.value ?? ''}
        onChange={(e) => {
          onChange({ ...c, value: e.target.value });
        }}
      >
        <option value="">{t('workflows.editor.choose')}</option>
        {!known && c.value && <option value={c.value}>{c.value}</option>}
        {references.map((r) => (
          <option key={r.value} value={r.value}>
            {r.label}
          </option>
        ))}
      </Select>
      <Select
        id={`${id}-op`}
        label={t('workflows.editor.compareOp')}
        required
        value={c.op ?? ''}
        onChange={(e) => {
          const op = e.target.value;
          const { operand, ...rest } = c;
          onChange(op === 'empty' ? { ...rest, op } : { ...rest, op, operand: operand ?? '' });
        }}
      >
        {ops.map((op) => (
          <option key={op} value={op}>
            {t(`workflows.choice.op.${op}`)}
          </option>
        ))}
      </Select>
      {c.op !== 'empty' && (
        <TextField
          id={`${id}-operand`}
          label={t('workflows.editor.compareWith')}
          value={c.operand ?? ''}
          onChange={(e) => {
            onChange({ ...c, operand: e.target.value });
          }}
        />
      )}
      <Toolbar>
        <Button variant="ghost" size="sm" onClick={onRemove}>
          {t('workflows.editor.removeComparison', { n })}
        </Button>
      </Toolbar>
    </div>
  );
}
