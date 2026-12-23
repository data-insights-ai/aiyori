// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, TextField, Toolbar } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { FieldProps } from './context';
import { FieldGroup } from './ListFields';

type Pairs = [string, string][];

const pairsOf = (v: unknown): Pairs =>
  v !== null && typeof v === 'object' && !Array.isArray(v)
    ? Object.entries(v).map(([k, x]) => [k, typeof x === 'string' ? x : ''])
    : [];

/** Whether an earlier pair has the name of the i-th. */
const taken = (pairs: Pairs, i: number) => pairs.findIndex(([k]) => k === pairs[i]?.[0]) < i;

/** The object of the pairs, a name's first value standing; no pair is left
 * out, as a field that is not set. */
const objectOrNothing = (pairs: Pairs) =>
  pairs.length === 0 ? undefined : Object.fromEntries(pairs.filter((_, i) => !taken(pairs, i)));

/** A name for one more pair that none has yet. */
function freeName(pairs: Pairs): string {
  let n = pairs.length + 1;
  while (pairs.some(([k]) => k === `field${String(n)}`)) n += 1;
  return `field${String(n)}`;
}

/** The pairs as a list, which the object they are stored as cannot hold
 * while two have one name, as they do while one is typed (`name` on the
 * way to `name2`). Another value from outside (a conflict's reload) starts
 * the list anew. */
function usePairs(value: unknown, set: (value: unknown) => void) {
  const [held, setHeld] = useState(() => ({ of: JSON.stringify(value), pairs: pairsOf(value) }));
  const now = JSON.stringify(value);
  if (held.of !== now) setHeld({ of: now, pairs: pairsOf(value) });
  return {
    pairs: held.pairs,
    put: (pairs: Pairs) => {
      const next = objectOrNothing(pairs);
      setHeld({ of: JSON.stringify(next), pairs });
      set(next);
    },
  };
}

/**
 * A call's body: named texts, one row each with its name, its value (where
 * values of the trigger and earlier steps go between double braces) and
 * its Remove, and Add for another while there is room. A name used twice
 * is marked: only the first counts.
 */
export function PairsField({ id, field, value, set, text }: FieldProps) {
  const { t } = useTranslation();
  const { pairs, put } = usePairs(value, set);
  const values = field.schema.additionalProperties;
  const maxValue = typeof values === 'object' ? values.maxLength : undefined;
  return (
    <FieldGroup id={id} field={field} text={text} gap={8}>
      {pairs.map(([name, v], i) => (
        <div key={i} className="workflow-editor-row">
          <TextField
            id={`${id}-${String(i)}-name`}
            label={t('workflows.editor.fieldName', { n: i + 1 })}
            mono
            {...(taken(pairs, i)
              ? { hint: t('workflows.editor.fieldTwice'), hintTone: 'error' as const }
              : { hintTone: text.hintTone })}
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
            put([...pairs, [freeName(pairs), '']]);
          }}
        >
          {t('workflows.editor.addItem', { name: text.label })}
        </Button>
      </Toolbar>
    </FieldGroup>
  );
}
