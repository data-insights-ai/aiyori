// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { DateField, MultiComboBox, TextArea, TextField } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { regional } from '../../i18n/regional';
import { FormDialog } from '../../ui/page/dialogs';
import { ErrorText } from '../../ui/ErrorText';
import { useTimeZone } from '../people';
import { PeoplePicker } from '../people/picker';
import { addDays, atDayTime, dayIn } from '../../ui/when';
import { type Hold, type HoldChannel, type HoldInput, useHoldChannelSearch } from './queries';
import { maxReason } from './ReasonDialog';

/** A day of the date field ("2026-11-29") as the instant it starts in
 * `zone`; `after` is the start of the day after. */
function startOf(day: string, zone: string, after = false): string {
  return atDayTime(after ? addDays(day, 1) : day, 0, 0, zone)?.toISOString() ?? '';
}

/** The day an instant falls on in `zone`; `before` the day before it,
 * the last a hold's end keeps. */
function dayOf(at: string | undefined, zone: string, before = false): string {
  if (!at) return '';
  const day = dayIn(new Date(at), zone);
  return before ? addDays(day, -1) : day;
}

/** The form's fields: what a hold names, and why. */
interface Fields {
  matter: string;
  description: string;
  custodians: string[];
  channels: HoldChannel[];
  from: string;
  to: string;
  reason: string;
}

function fieldsOf(hold: Hold | undefined, zone: string): Fields {
  return {
    matter: hold?.matter ?? '',
    description: hold?.description ?? '',
    custodians: hold?.custodians.map((c) => c.personId) ?? [],
    channels: hold?.channels ?? [],
    from: dayOf(hold?.from, zone),
    to: dayOf(hold?.to, zone, true),
    reason: '',
  };
}

/** What the fields ask of the server; the last day kept ends the range. */
function inputOf(f: Fields, zone: string): HoldInput {
  return {
    matter: f.matter.trim(),
    description: f.description.trim(),
    custodians: f.custodians,
    channels: f.channels.map((c) => c.id),
    ...(f.from ? { from: startOf(f.from, zone) } : {}),
    ...(f.to ? { to: startOf(f.to, zone, true) } : {}),
    reason: f.reason.trim(),
  };
}

const complete = (f: Fields) =>
  f.matter.trim() !== '' && f.reason.trim() !== '' && f.custodians.length + f.channels.length > 0;

/** The fields and their change. */
interface FieldProps {
  id: string;
  fields: Fields;
  set: (patch: Partial<Fields>) => void;
}

/**
 * Creates a hold, or changes one, in a side dialog: the matter, the
 * custodians (people), the channels and an optional range of days, and
 * why. A hold never takes a search query.
 */
export function HoldForm({
  hold,
  save,
  onClose,
}: {
  hold?: Hold;
  save: {
    mutate: (body: HoldInput, o: { onSuccess: () => void }) => void;
    isPending: boolean;
    error: Error | null;
  };
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const zone = useTimeZone();
  const id = useId();
  const [fields, setFields] = useState(() => fieldsOf(hold, zone));
  const set = (patch: Partial<Fields>) => {
    setFields((f) => ({ ...f, ...patch }));
  };
  return (
    <FormDialog
      eyebrow={t('holds.title')}
      title={t(hold ? 'holds.edit' : 'holds.new')}
      lede={t('holds.formLede')}
      submitLabel={t(hold ? 'holds.save' : 'holds.create')}
      pending={save.isPending}
      canSubmit={complete(fields)}
      onSubmit={() => {
        save.mutate(inputOf(fields, zone), { onSuccess: onClose });
      }}
      onClose={onClose}
    >
      <WhatAndWho id={id} fields={fields} set={set} />
      <WhenAndWhy id={id} fields={fields} set={set} />
      <ErrorText error={save.error} invalid={t('holds.invalid')} conflict={t('holds.conflict')} />
    </FormDialog>
  );
}

/** The matter, its description, the custodians and the channels. */
function WhatAndWho({ id, fields, set }: FieldProps) {
  const { t } = useTranslation();
  return (
    <>
      <TextField
        id={`${id}-matter`}
        label={t('holds.matter')}
        hint={t('holds.matterHint')}
        value={fields.matter}
        maxLength={200}
        required
        onChange={(event) => {
          set({ matter: event.target.value });
        }}
      />
      <TextArea
        id={`${id}-description`}
        label={t('holds.description')}
        value={fields.description}
        maxLength={4000}
        onChange={(event) => {
          set({ description: event.target.value });
        }}
      />
      <PeoplePicker
        id={`${id}-custodians`}
        label={t('holds.custodians')}
        hint={t('holds.custodiansHint')}
        values={fields.custodians}
        onChange={(custodians) => {
          set({ custodians });
        }}
        peopleOnly
      />
      <HoldChannelPicker
        id={`${id}-channels`}
        values={fields.channels}
        onChange={(channels) => {
          set({ channels });
        }}
      />
    </>
  );
}

/** The days kept and the reason. */
function WhenAndWhy({ id, fields, set }: FieldProps) {
  const { t, i18n } = useTranslation();
  return (
    <>
      <DateField
        id={`${id}-from`}
        label={t('holds.from')}
        hint={t('holds.fromHint')}
        value={fields.from}
        onChange={(from) => {
          set({ from });
        }}
        locale={regional(i18n.language)}
        weekStartsOn={1}
      />
      <DateField
        id={`${id}-to`}
        label={t('holds.to')}
        hint={t('holds.toHint')}
        value={fields.to}
        onChange={(to) => {
          set({ to });
        }}
        locale={regional(i18n.language)}
        weekStartsOn={1}
        {...(fields.from ? { min: fields.from } : {})}
      />
      <TextArea
        id={`${id}-reason`}
        label={t('holds.reason')}
        hint={t('holds.reasonHint')}
        value={fields.reason}
        maxLength={maxReason}
        required
        onChange={(event) => {
          set({ reason: event.target.value });
        }}
      />
    </>
  );
}

/** Chooses the channels to hold by name: public and private ones, whether
 * or not the compliance account is a member; the chosen keep their names. */
function HoldChannelPicker({
  id,
  values,
  onChange,
}: {
  id: string;
  values: HoldChannel[];
  onChange: (values: HoldChannel[]) => void;
}) {
  const { t } = useTranslation();
  const [query, setQuery] = useState('');
  const found = useHoldChannelSearch(query).data ?? [];
  const known = [...values, ...found.filter((c) => !values.some((v) => v.id === c.id))];
  return (
    <MultiComboBox
      id={id}
      label={t('holds.channels')}
      hint={t('holds.channelsHint')}
      options={known.map((c) => ({
        value: c.id,
        label: c.name,
        detail: [t(`holds.kind.${c.kind}`)],
      }))}
      values={values.map((c) => c.id)}
      onChange={(ids) => {
        onChange(ids.map((v) => known.find((c) => c.id === v)).filter((c) => c !== undefined));
      }}
      onQueryChange={(q) => {
        setQuery(q.slice(0, 80));
      }}
      toggleLabel={t('holds.channelsToggle')}
      emptyLabel={t('holds.channelsEmpty')}
      removeLabel={(name) => t('holds.channelsRemove', { name })}
      placeholder={t('holds.channelsPlaceholder')}
    />
  );
}
