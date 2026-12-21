// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, TextField, Toolbar } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import type { FieldProps } from './context';
import { FieldGroup } from './ListFields';

type Pairs = [string, string][];

const pairsOf = (v: unknown): Pairs =>
  v !== null && typeof v === 'object' && !Array.isArray(v)
    ? Object.entries(v).map(([k, x]) => [k, typeof x === 'string' ? x : ''])
    : [];

/** No pair is left out, as a field that is not set. */
const objectOrNothing = (pairs: Pairs) =>
  pairs.length === 0 ? undefined : Object.fromEntries(pairs);

/**
 * A call's body: named texts, one row each with its name, its value (where
 * values of the trigger and earlier steps go between double braces) and
 * its Remove, and Add for another while there is room.
 */
export function PairsField({ id, field, value, set, text }: FieldProps) {
  const { t } = useTranslation();
  const pairs = pairsOf(value);
  const values = field.schema.additionalProperties;
  const maxValue = typeof values === 'object' ? values.maxLength : undefined;
  const put = (next: Pairs) => {
    set(objectOrNothing(next));
  };
  return (
    <FieldGroup id={id} field={field} text={text} gap={8}>
      {pairs.map(([name, v], i) => (
        <div key={i} className="workflow-editor-row">
          <TextField
            id={`${id}-${String(i)}-name`}
            label={t('workflows.editor.fieldName', { n: i + 1 })}
            mono
            hintTone={text.hintTone}
            value={name}
            maxLength={64}
            onChange={(e) => {
              put(pairs.map((p, j) => (j === i ? [e.target.value, p[1]] : p)));
            }}
          />
          <TextField
            id={`${id}-${String(i)}-value`}
            label={t('workflows.editor.fieldValue', { n: i + 1 })}
            hintTone={text.hintTone}
            value={v}
            maxLength={maxValue}
            onChange={(e) => {
              put(pairs.map((p, j) => (j === i ? [p[0], e.target.value] : p)));
            }}
          />
          <Button
            variant="ghost"
            aria-label={t('workflows.editor.removeItem', { name: name || text.label })}
            onClick={() => {
              put(pairs.filter((_, j) => j !== i));
            }}
          >
            {t('workflows.editor.remove')}
          </Button>
        </div>
      ))}
      <Toolbar>
        <Button
          variant="secondary"
          size="sm"
          disabled={pairs.length >= (field.schema.maxProperties ?? 50)}
          onClick={() => {
            put([...pairs, [`field${String(pairs.length + 1)}`, '']]);
          }}
        >
          {t('workflows.editor.addItem', { name: text.label })}
        </Button>
      </Toolbar>
    </FieldGroup>
  );
}
