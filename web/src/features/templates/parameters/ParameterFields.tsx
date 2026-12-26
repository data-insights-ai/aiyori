// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { MultiComboBox, Select, TextArea, TextField, TimeField } from '@data-insights-ai/ui';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import { regional } from '../../../i18n/regional';
import { ChannelField } from '../../assistant';
import { ChannelPicker } from '../../chat/channels';
import { useMe } from '../../identity';
import { PeoplePicker } from '../../people/picker';
import type { Parameter } from '../queries';
import type { Values } from './values';

interface ControlProps {
  id: string;
  parameter: Parameter;
  label: string;
  /** What the preview found wrong with the value, else empty. */
  problem: string;
  value: unknown;
  set: (value: unknown) => void;
}

const strings = (v: unknown): string[] =>
  Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string') : [];
const text = (v: unknown) => (typeof v === 'string' ? v : '');
const hintOf = (problem: string) =>
  problem ? { hint: problem, hintTone: 'error' as const } : { hint: '' };

// An address as the guest invitation takes it; the server checks it again.
const address = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;
const weekdays = ['mon', 'tue', 'wed', 'thu', 'fri', 'sat', 'sun'];
const zones =
  typeof Intl.supportedValuesOf === 'function' ? Intl.supportedValuesOf('timeZone') : [];

/**
 * A template's parameters as a form, each with the control of its type:
 * the channel and people pickers the app has elsewhere, the design
 * system's time, list and choice fields. Every value is required, as the
 * server needs each to render the parts.
 */
export function ParameterFields({
  parameters,
  labels,
  values,
  problems,
  onChange,
}: {
  parameters: readonly Parameter[];
  labels: Record<string, string>;
  values: Values;
  problems: Map<string, string[]>;
  onChange: (change: (values: Values) => Values) => void;
}) {
  const id = useId();
  return parameters.map((p) => {
    const Control = controls[p.type] ?? TextControl;
    return (
      <Control
        key={p.name}
        id={`${id}-${p.name}`}
        parameter={p}
        label={labels[p.name] ?? p.name}
        problem={(problems.get(p.name) ?? []).join(' ')}
        value={values[p.name]}
        set={(v) => {
          onChange((all) => ({ ...all, [p.name]: v }));
        }}
      />
    );
  });
}

function ChannelControl({ id, label, problem, value, set }: ControlProps) {
  return (
    <ChannelField
      id={id}
      label={label}
      required
      value={text(value)}
      onChange={set}
      {...hintOf(problem)}
    />
  );
}

function ChannelsControl({ id, label, problem, value, set }: ControlProps) {
  const { t } = useTranslation();
  const me = useMe().data?.id ?? '';
  return (
    <ChannelPicker
      id={id}
      label={label}
      hint={problem || t('templates.form.channelsHint')}
      hintTone={problem ? 'error' : 'neutral'}
      me={me}
      values={strings(value)}
      onChange={set}
    />
  );
}

function PeopleControl({ id, parameter, label, problem, value, set }: ControlProps) {
  const many = parameter.type === 'people';
  const values = many ? strings(value) : strings([value]).filter(Boolean);
  return (
    <PeoplePicker
      id={id}
      label={label}
      {...(problem ? { hint: problem, invalid: true } : {})}
      values={values}
      onChange={(next) => {
        // One person: a new choice replaces the one before.
        set(many ? next : (next.at(-1) ?? ''));
      }}
    />
  );
}

/** Entries typed one by one: email addresses, each checked as typed, or
 * words. */
function TypedListControl({ id, parameter, label, problem, value, set }: ControlProps) {
  const { t } = useTranslation();
  const addresses = parameter.type === 'addresses';
  return (
    <MultiComboBox
      id={id}
      label={label}
      required
      {...(problem
        ? hintOf(problem)
        : { hint: t(addresses ? 'templates.form.addressesHint' : 'templates.form.wordsHint') })}
      values={strings(value)}
      onChange={set}
      freeEntry
      maxLength={addresses ? 254 : 50}
      {...(addresses
        ? {
            validate: (v: string) => address.test(v),
            invalidLabel: t('templates.form.notAnAddress'),
          }
        : {})}
      removeLabel={(name) => t('templates.form.remove', { name })}
    />
  );
}

function WeekdaysControl({ id, label, problem, value, set }: ControlProps) {
  const { t } = useTranslation();
  return (
    <MultiComboBox
      id={id}
      label={label}
      required
      {...hintOf(problem)}
      values={strings(value)}
      onChange={(next) => {
        // In the week's order, whatever order they were chosen in.
        set(weekdays.filter((d) => next.includes(d)));
      }}
      options={weekdays.map((d) => ({ value: d, label: t(`workflows.choice.weekdays.${d}`) }))}
      toggleLabel={t('templates.form.showValues', { name: label })}
      removeLabel={(name) => t('templates.form.remove', { name })}
    />
  );
}

function TimeControl({ id, label, problem, value, set }: ControlProps) {
  const { i18n } = useTranslation();
  return (
    <TimeField
      id={id}
      label={label}
      required
      {...hintOf(problem)}
      locale={regional(i18n.language)}
      value={text(value)}
      onChange={set}
    />
  );
}

/** Every IANA zone the browser knows, and the value if it is another. */
function TimeZoneControl({ id, label, problem, value, set }: ControlProps) {
  const current = text(value);
  const shown = current && !zones.includes(current) ? [current, ...zones] : zones;
  return (
    <Select
      id={id}
      label={label}
      required
      {...hintOf(problem)}
      value={current}
      onChange={(e) => {
        set(e.target.value);
      }}
    >
      {shown.map((zone) => (
        <option key={zone} value={zone}>
          {zone.replaceAll('_', ' ')}
        </option>
      ))}
    </Select>
  );
}

function ChoiceControl({ id, parameter, label, problem, value, set }: ControlProps) {
  const { t } = useTranslation();
  return (
    <Select
      id={id}
      label={label}
      required
      {...hintOf(problem)}
      value={text(value)}
      onChange={(e) => {
        set(e.target.value);
      }}
    >
      <option value="">{t('templates.form.choose')}</option>
      {(parameter.values ?? []).map((v) => (
        <option key={v} value={v}>
          {v}
        </option>
      ))}
    </Select>
  );
}

/** A text: a field for a short one, an area for one of more than a line. */
function TextControl({ id, parameter, label, problem, value, set }: ControlProps) {
  const long = (parameter.maxLength ?? 0) > 100;
  const Field = long ? TextArea : TextField;
  return (
    <Field
      id={id}
      label={label}
      required
      {...hintOf(problem)}
      value={text(value)}
      maxLength={parameter.maxLength}
      onChange={(e: { target: { value: string } }) => {
        set(e.target.value);
      }}
    />
  );
}

const controls: Partial<Record<Parameter['type'], (p: ControlProps) => React.JSX.Element>> = {
  channel: ChannelControl,
  channels: ChannelsControl,
  person: PeopleControl,
  people: PeopleControl,
  addresses: TypedListControl,
  text: TextControl,
  words: TypedListControl,
  timeOfDay: TimeControl,
  weekdays: WeekdaysControl,
  timeZone: TimeZoneControl,
  choice: ChoiceControl,
};
