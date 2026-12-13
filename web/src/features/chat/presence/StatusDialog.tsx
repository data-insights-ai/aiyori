// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Dialog, DialogFooter, Select, TextField } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useTimeZone } from '../../people';
import { addDays, dayIn, endOfDay, wallClock } from '../../../ui/when';

import { ErrorText } from '../../../ui/ErrorText';
import { type UserStatus, useSetStatus } from './peopleQueries';
import './presence.css';

const suggestions = ['💬', '🎧', '🍕', '🏖️', '🤒', '🚀'];
const durations = ['never', '30m', '1h', '4h', 'today', 'week'] as const;
type Duration = (typeof durations)[number];

/** When a status chosen to last `d` ends, from now, in `zone`. */
function endOf(d: Duration, zone: string, now = new Date()): string | undefined {
  const today = dayIn(now, zone);
  switch (d) {
    case 'never':
      return undefined;
    case '30m':
      return new Date(now.getTime() + 30 * 60_000).toISOString();
    case '1h':
      return new Date(now.getTime() + 60 * 60_000).toISOString();
    case '4h':
      return new Date(now.getTime() + 4 * 60 * 60_000).toISOString();
    case 'today':
      return endOfDay(today, zone)?.toISOString();
    case 'week':
      // The end of Sunday, as a week ends in the languages Aiyori has.
      return endOfDay(addDays(today, (7 - wallClock(now, zone).weekday) % 7), zone)?.toISOString();
  }
}

/** Sets, changes or clears the person's own status. */
export function StatusDialog({
  current,
  onClose,
}: {
  current: UserStatus | undefined;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const zone = useTimeZone();
  const id = useId();
  const save = useSetStatus();
  const [emoji, setEmoji] = useState(current?.emoji ?? '');
  const [text, setText] = useState(current?.text ?? '');
  const [duration, setDuration] = useState<Duration>('never');
  const done = { onSuccess: onClose };
  const empty = emoji.trim() === '' && text.trim() === '';

  return (
    <Dialog
      open
      onClose={onClose}
      title={t('people.status.title')}
      closeLabel={t('chat.thread.close')}
      placement="side"
      size="sm"
      onSubmit={(event) => {
        event.preventDefault();
        if (empty) return;
        const until = endOf(duration, zone);
        save.mutate({ emoji, text, ...(until ? { until } : {}) }, done);
      }}
    >
      <div className="status-form">
        <EmojiField id={`${id}-emoji`} emoji={emoji} onEmoji={setEmoji} />
        <TextField
          id={`${id}-text`}
          label={t('people.status.text')}
          value={text}
          maxLength={100}
          placeholder={t('people.status.placeholder')}
          onChange={(event) => {
            setText(event.target.value);
          }}
        />
        <Select
          id={`${id}-until`}
          label={t('people.status.until')}
          value={duration}
          onChange={(event) => {
            setDuration(event.target.value as Duration);
          }}
        >
          {durations.map((d) => (
            <option key={d} value={d}>
              {t(`people.status.durations.${d}`)}
            </option>
          ))}
        </Select>
        <ErrorText error={save.error} invalid={t('people.status.invalid')} />
      </div>
      <DialogFooter>
        {current && (
          <Button
            variant="secondary"
            onClick={() => {
              save.mutate(undefined, done);
            }}
          >
            {t('people.status.clear')}
          </Button>
        )}
        <Button variant="secondary" onClick={onClose}>
          {t('chat.message.cancel')}
        </Button>
        <Button type="submit" loading={save.isPending} disabled={empty}>
          {t('people.status.save')}
        </Button>
      </DialogFooter>
    </Dialog>
  );
}

/** The emoji, typed or picked from a few. */
function EmojiField({
  id,
  emoji,
  onEmoji,
}: {
  id: string;
  emoji: string;
  onEmoji: (emoji: string) => void;
}) {
  const { t } = useTranslation();
  return (
    <>
      <TextField
        id={id}
        label={t('people.status.emoji')}
        value={emoji}
        maxLength={32}
        onChange={(event) => {
          onEmoji(event.target.value);
        }}
      />
      <div className="status-suggestions" role="group" aria-label={t('people.status.suggestions')}>
        {suggestions.map((s) => (
          <Button
            key={s}
            variant="ghost"
            size="sm"
            aria-pressed={emoji === s}
            aria-label={t('people.status.useEmoji', { emoji: s })}
            onClick={() => {
              onEmoji(s);
            }}
          >
            {s}
          </Button>
        ))}
      </div>
    </>
  );
}
