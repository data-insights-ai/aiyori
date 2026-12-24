// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Select, Stack } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ChannelField, useAssistants } from '../../assistant';
import { usePersonLookup } from '../../people/directory';
import { PeoplePicker } from '../../people/picker';
import { type FieldProps, useEditing } from './context';
import { useReferenceLabel } from './TextValue';

// A field that names a place, a person or an agent takes an id, or a
// whole value of that type the engine produced ({{trigger.author}}), never
// text (docs/explanation/workflows.md, "Data fills text, never targets"): each is chosen from
// a list, so nothing else can be typed in.

const reference = (v: unknown) => typeof v === 'string' && v.startsWith('{{');

/** The references of one type, as options whose value is {{…}}. */
function useOptions(type: string, references: FieldProps['references']) {
  const label = useReferenceLabel();
  return references
    .filter((r) => r.type === type)
    .map((r) => ({ value: `{{${r.ref}}}`, label: label(r) }));
}

/**
 * Where a step acts or a trigger listens: the workflow's channel (the
 * field left out), a place the trigger or an earlier step gave, or
 * another channel found by name. A workspace workflow acts in each run's
 * channel and names no other (docs/explanation/workflows.md, "A label as a place"); a person's
 * own has no channel and names each place.
 */
export function PlaceField({ id, field, value, set, text, references }: FieldProps) {
  const { t } = useTranslation();
  const { workspace, personal } = useEditing();
  const options = useOptions('place', references);
  const [other, setOther] = useState(false);
  const current = typeof value === 'string' ? value : '';
  const mode = reference(current) ? current : current !== '' || other ? 'channel' : '';
  return (
    <Stack gap={8}>
      <Select
        id={id}
        {...text}
        required={field.required}
        value={mode}
        onChange={(e) => {
          const next = e.target.value;
          setOther(next === 'channel');
          set(next === 'channel' ? undefined : next);
        }}
      >
        {!field.required && (
          <option value="">
            {t(
              personal
                ? 'workflows.editor.choose'
                : workspace
                  ? 'workflows.editor.runChannel'
                  : 'workflows.editor.thisChannel',
            )}
          </option>
        )}
        {field.required && <option value="">{t('workflows.editor.choose')}</option>}
        {options.map((o) => (
          <option key={o.value} value={o.value}>
            {o.label}
          </option>
        ))}
        {(!workspace || mode === 'channel') && (
          <option value="channel">{t('workflows.editor.otherChannel')}</option>
        )}
      </Select>
      {mode === 'channel' && (
        <ChannelField
          id={`${id}-channel`}
          label={t('workflows.editor.channelOf', { name: text.label })}
          value={reference(current) ? '' : current}
          onChange={(channelId) => {
            set(channelId === '' ? undefined : channelId);
          }}
        />
      )}
    </Stack>
  );
}

/** The people to choose from: the directory as one types, the persons
 * the trigger or an earlier step gave, and those chosen already by name. */
function usePeopleOptions(values: string[], references: FieldProps['references']) {
  const lookup = usePersonLookup();
  const refs = useOptions('person', references);
  const chosen = values
    .filter((v) => !reference(v))
    .map((v) => ({ value: v, label: lookup(v)?.displayName ?? v }));
  return [...refs, ...chosen];
}

/** People from the directory or given by the trigger or an earlier step:
 * several for a list (people), else one, which another choice replaces. */
export function PeopleField({ id, field, value, set, text, references }: FieldProps) {
  const many = field.control === 'people';
  const values = (Array.isArray(value) ? value : [value]).filter(
    (v): v is string => typeof v === 'string' && v !== '',
  );
  const also = usePeopleOptions(values, references);
  return (
    <PeoplePicker
      id={id}
      label={text.label}
      {...(text.hint ? { hint: text.hint } : {})}
      invalid={text.hintTone === 'error'}
      values={values}
      also={also}
      onChange={(next) => {
        set(many ? (next.length === 0 ? undefined : next) : next.at(-1));
      }}
    />
  );
}

/** An enabled agent that runs in Aiyori, by name; an agent is never a
 * value a run produced. The assistants are the agents of runtime hosted. */
export function AgentField({ id, field, value, set, text }: FieldProps) {
  const { t } = useTranslation();
  const assistants = useAssistants();
  const current = typeof value === 'string' ? value : '';
  const enabled = (assistants.data ?? []).filter((a) => !a.disabled || a.id === current);
  const known = enabled.some((a) => a.id === current);
  return (
    <Select
      id={id}
      {...text}
      required={field.required}
      value={current}
      onChange={(e) => {
        set(e.target.value);
      }}
    >
      <option value="">{t('workflows.editor.choose')}</option>
      {current !== '' && !known && (
        <option value={current}>{t('workflows.editor.unknownAgent')}</option>
      )}
      {enabled.map((a) => (
        <option key={a.id} value={a.id}>
          {a.displayName}
        </option>
      ))}
    </Select>
  );
}

/** A message or an entry the trigger or an earlier step gave: nothing
 * else names one, so it is chosen from those alone. */
export function GivenField({ id, field, value, set, text, references }: FieldProps) {
  const { t } = useTranslation();
  const options = useOptions(field.control, references);
  const current = typeof value === 'string' ? value : '';
  return (
    <Select
      id={id}
      {...text}
      required={field.required}
      value={current}
      onChange={(e) => {
        set(e.target.value);
      }}
    >
      <option value="">
        {t(field.required ? 'workflows.editor.choose' : 'workflows.editor.noValue')}
      </option>
      {current !== '' && !options.some((o) => o.value === current) && (
        <option value={current}>{current}</option>
      )}
      {options.map((o) => (
        <option key={o.value} value={o.value}>
          {o.label}
        </option>
      ))}
    </Select>
  );
}
