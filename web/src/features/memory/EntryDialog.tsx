// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { DateField, Dialog, DialogFooter, Select, Stack, TextArea } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { regional } from '../../i18n/regional';
import { useMembers } from '../chat';
import { ErrorText } from '../../ui/ErrorText';
import { SaveActions } from './SaveFooter';
import { type ChannelEntry, type ChannelEntryChange, useSaveEntry } from './queries';
import { usePeople } from '../people/directory';
import { useTimeZone } from '../people';
import { atDayTime, dayIn } from '../../ui/when';

/** What the dialog does: accept a proposal, confirm an entry automation
 * put in effect, edit an entry, or reopen a done action item, which needs
 * a new day. */
export type EntryMode = 'accept' | 'confirm' | 'edit' | 'reopen';

/** An action item is due at nine in the morning of its day, in the
 * person's time zone. */
const dueHour = 9;

/** The day (YYYY-MM-DD) of an instant in `zone`. */
function dayOf(at: string | undefined, zone: string): string {
  return at ? dayIn(new Date(at), zone) : '';
}

/** A due day as its instant: 9:00 in `zone`. */
function dueOf(day: string, zone: string): string | undefined {
  return atDayTime(day, dueHour, 0, zone)?.toISOString();
}

/** What the person changed of entry: only the fields that differ. */
function changeOf(
  entry: ChannelEntry,
  edit: { text: string; owner: string; day: string; zone: string; reopen: boolean },
): ChannelEntryChange {
  const action = entry.kind === 'actionItem';
  const change: ChannelEntryChange = {};
  if (edit.text.trim() !== entry.text) change.text = edit.text.trim();
  const owned = action || entry.kind === 'question';
  if (owned && edit.owner && edit.owner !== entry.ownerId) change.ownerId = edit.owner;
  const due = dueOf(edit.day, edit.zone);
  if (action && due && edit.day !== dayOf(entry.dueAt, edit.zone)) change.dueAt = due;
  if (edit.reopen) change.closed = false;
  return change;
}

/**
 * Edits an entry, or confirms a proposal with the person's edits: its
 * text, for an action item its owner, a person of the channel, and its
 * due day (saving tells the owner and sets their reminder), and for a
 * question whom it is asked.
 */
export function EntryDialog({
  entry,
  mode,
  onClose,
}: {
  entry: ChannelEntry;
  mode: EntryMode;
  onClose: () => void;
}) {
  const { t, i18n } = useTranslation();
  const zone = useTimeZone();
  const id = useId();
  const save = useSaveEntry(entry.channelId);
  const [text, setText] = useState(entry.text);
  const [owner, setOwner] = useState(entry.ownerId ?? '');
  const [day, setDay] = useState(dayOf(entry.dueAt, zone));
  const confirm = mode === 'accept' || mode === 'confirm';
  const action = entry.kind === 'actionItem';
  const submit = () => {
    const change = changeOf(entry, { text, owner, day, zone, reopen: mode === 'reopen' });
    save.mutate({ id: entry.id, confirm, change }, { onSuccess: onClose });
  };
  return (
    <Dialog
      open
      title={t(`memory.dialog.${mode}Title`)}
      closeLabel={t('memory.dialog.cancel')}
      placement="side"
      size="md"
      onClose={onClose}
      onSubmit={(event) => {
        event.preventDefault();
        submit();
      }}
    >
      <Stack variant="form">
        <TextArea
          id={`${id}-text`}
          label={t('memory.dialog.text')}
          value={text}
          maxLength={500}
          required
          onChange={(event) => {
            setText(event.target.value);
          }}
        />
        {entry.kind !== 'decision' && (
          <OwnerField
            id={`${id}-owner`}
            channelId={entry.channelId}
            value={owner}
            asked={!action}
            onChange={setOwner}
          />
        )}
        {action && (
          <DateField
            id={`${id}-due`}
            label={t('memory.dialog.due')}
            hint={t('memory.dialog.dueHint')}
            value={day}
            onChange={setDay}
            locale={regional(i18n.language)}
            weekStartsOn={1}
            required
          />
        )}
        <ErrorText error={save.error} />
      </Stack>
      <DialogFooter>
        <SaveActions
          label={t(confirm ? `memory.dialog.${mode}` : 'memory.dialog.save')}
          pending={save.isPending}
          onClose={onClose}
        />
      </DialogFooter>
    </Dialog>
  );
}

/** The people of the channel, one of whom does the action item, or is
 * asked the question (optional: an event rule reminds them while it stays
 * open). */
function OwnerField({
  id,
  channelId,
  value,
  asked,
  onChange,
}: {
  id: string;
  channelId: string;
  value: string;
  asked: boolean;
  onChange: (id: string) => void;
}) {
  const { t } = useTranslation();
  const members = useMembers(channelId).data ?? [];
  const person = usePeople();
  const people = members.map((m) => person(m.userId)).filter((p) => p.kind === 'person');
  return (
    <Select
      id={id}
      label={t(asked ? 'memory.dialog.asked' : 'memory.dialog.owner')}
      {...(asked ? { hint: t('memory.dialog.askedHint') } : {})}
      value={value}
      required={!asked}
      onChange={(event) => {
        onChange(event.target.value);
      }}
    >
      <option value="">{t('memory.dialog.chooseOwner')}</option>
      {people.map((p) => (
        <option key={p.id} value={p.id}>
          {p.displayName}
        </option>
      ))}
    </Select>
  );
}
