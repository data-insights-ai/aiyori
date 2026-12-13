// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Notice, NoticeTitle, Panel, Stack, TextField } from '@data-insights-ai/ui';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useTimeZone } from '../../people';
import { addDays, atDayTime, dayIn, wallClock } from '../../../ui/when';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import { ErrorText } from '../../../ui/ErrorText';
import { assistantTaskKeys } from '../tasks';
import { ChannelField } from '..';

/** The next weekday at the time of day "HH:MM" in `zone`, which keeps
 * the day: the first run of a task on weekdays. */
function nextWeekday(time: string, zone: string, now = new Date()): Date {
  const [h = 8, m = 0] = time.split(':').map(Number);
  for (let ahead = 0; ; ahead++) {
    const at = atDayTime(addDays(dayIn(now, zone), ahead), h, m, zone) ?? now;
    const weekday = wallClock(at, zone).weekday;
    if (at > now && weekday !== 0 && weekday !== 6) return at;
  }
}

function useSetMorningSummary() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: {
      assistantId: string;
      instruction: string;
      firstRunAt: string;
      timeZone: string;
      channelId?: string;
    }) => {
      const { data, error, response } = await api.POST('/assistant-tasks', {
        body: { ...body, repeat: 'weekdays' },
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: assistantTaskKeys }),
  });
}

/**
 * Offers a person who just set up their own assistant a ready recurring
 * task: a summary on weekdays at a time, of a channel they read if they
 * choose one, answered in their direct conversation with it and paid as
 * their own use. The instruction is in their language, so the assistant
 * answers in it. Nothing runs unless they set it up.
 */
export function MorningSummary({ assistantId, name }: { assistantId: string; name: string }) {
  const { t } = useTranslation();
  const zone = useTimeZone();
  const id = useId();
  const set = useSetMorningSummary();
  const [time, setTime] = useState('08:00');
  const [channelId, setChannelId] = useState('');
  if (set.data)
    return (
      <Notice tone="ok" variant="line">
        <NoticeTitle>{t('assistants.morning.set', { name, time })}</NoticeTitle>
      </Notice>
    );
  return (
    <Panel title={t('assistants.morning.title', { name })} heading={3}>
      <form
        onSubmit={(event) => {
          event.preventDefault();
          set.mutate({
            assistantId,
            instruction: t('assistants.morning.instruction'),
            firstRunAt: nextWeekday(time, zone).toISOString(),
            timeZone: Intl.DateTimeFormat().resolvedOptions().timeZone,
            ...(channelId ? { channelId } : {}),
          });
        }}
      >
        <Stack variant="form">
          <p className="hint">{t('assistants.morning.intro', { name })}</p>
          <TextField
            id={`${id}-time`}
            label={t('assistants.morning.time')}
            type="time"
            value={time}
            required
            onChange={(event) => {
              setTime(event.target.value);
            }}
          />
          <ChannelField
            id={`${id}-channel`}
            label={t('assistants.morning.channel')}
            value={channelId}
            onChange={setChannelId}
          />
          <div>
            <Button type="submit" loading={set.isPending}>
              {t('assistants.morning.setUp')}
            </Button>
          </div>
          <ErrorText error={set.error} invalid={t('assistants.morning.invalid')} />
        </Stack>
      </form>
    </Panel>
  );
}
