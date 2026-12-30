// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Select, Stack } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { ChannelField } from '../../../assistant';
import { useMe } from '../../../identity';
import { AgentThere } from '../../../invocations/access';
import { usePersonLookup } from '../../../people/directory';
import { PeoplePicker } from '../../../people/picker';
import { type FieldProps, useEditing } from '../context';
import { at, setAt } from '../draft';
import { useAskableAgents } from './agents';
import { NamedField } from './NamedField';
import { useReferenceLabel } from '../TextValue';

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
 * own has no channel and names each place. Another channel not chosen yet
 * is the empty text, which the server refuses: without the field the step
 * would act in the workflow's own channel.
 */
export function PlaceField({ id, field, path, value, set, text, references }: FieldProps) {
  const { t } = useTranslation();
  const { workspace, personal, change } = useEditing();
  const options = useOptions('place', references);
  const mode = typeof value !== 'string' ? '' : reference(value) ? value : 'channel';
  const other = (channelId: string) => {
    change((d) => setAt(d, path, channelId));
  };
  return (
    <Stack gap={8}>
      <Select
        id={id}
        {...text}
        {...(value === '' ? { hint: '', hintTone: 'neutral' } : {})}
        required={field.required}
        value={mode}
        onChange={(e) => {
          if (e.target.value === 'channel') other('');
          else set(e.target.value);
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
          required
          value={String(value)}
          onChange={other}
          {...(value === '' ? { hint: t('workflows.problem.needed'), hintTone: 'error' } : {})}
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

/** An enabled agent, in Aiyori or outside, by name; an agent is never a
 * value a run produced. Under it what keeps it from answering in the
 * step's place, where the definition names that. */
export function AgentField(props: FieldProps) {
  const { t } = useTranslation();
  const { definition, home } = useEditing();
  // Whoever saves a workflow is whom it acts for.
  const me = useMe().data?.id;
  const { place = home.channelId } = (at(definition, props.path.slice(0, -1)) ?? {}) as {
    place?: unknown;
  };
  const named = typeof place === 'string' && place !== '' && !reference(place);
  return (
    <div>
      <NamedField
        field={props}
        offered={useAskableAgents(props.value)}
        unknown={t('workflows.editor.unknownAgent')}
      />
      {named && typeof props.value === 'string' && props.value !== '' && (
        <AgentThere agentId={props.value} channelId={place} asker={me} />
      )}
    </div>
  );
}

/** A message, an entry or a document the trigger or an earlier step gave:
 * nothing else names one, so it is chosen from those alone. */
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
