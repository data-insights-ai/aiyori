// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Notice, NoticeTitle, Panel, Stack, TextField } from '@data-insights-ai/ui';
import { useMutation } from '@tanstack/react-query';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useTimeZone } from '../../people';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import { ErrorText } from '../../../ui/ErrorText';
import { ChannelField } from '..';

/** The weekdays of a workflow's schedule trigger. */
const weekdays = ['mon', 'tue', 'wed', 'thu', 'fri'];

/** Sets up the summary as the person's own workflow (ADR 0037): on
 * weekdays at the time in their zone, the agent answers in their direct
 * conversation with it, which opens first, reading the channel they chose
 * as them. Settings → Workflows lists it,
 * and workflow.changed tells the list. */
function useSetMorningSummary() {
  return useMutation({
    mutationFn: async (s: {
      agentId: string;
      name: string;
      instruction: string;
      time: string;
      timeZone: string;
      channelId: string;
    }) => {
      const direct = await api.POST('/direct-channels', { body: { userIds: [s.agentId] } });
      if (direct.error) fail(direct.error, direct.response);
      const { data, error, response } = await api.POST('/workflows', {
        body: {
          scope: 'person',
          name: s.name,
          definition: {
            trigger: { kind: 'schedule', times: [s.time], timeZone: s.timeZone, weekdays },
            steps: [
              {
                id: 'summary',
                kind: 'agent',
                agentId: s.agentId,
                place: direct.data.id,
                instruction: s.instruction,
                ...(s.channelId ? { reads: s.channelId } : {}),
                thread: 'none',
              },
            ],
          },
        },
      });
      if (error) fail(error, response);
      return data;
    },
  });
}

/**
 * Offers a person who just set up their own assistant a ready workflow of
 * their own: a summary on weekdays at a time, of a channel they read if
 * they choose one, answered in their direct
 * conversation with it and paid as their own use. The instruction is in
 * their language, so the assistant answers in it. Nothing runs unless
 * they set it up.
 */
export function MorningSummary({ agentId, name }: { agentId: string; name: string }) {
  const { t } = useTranslation();
  const zone = useTimeZone();
  const id = useId();
  const set = useSetMorningSummary();
  const [time, setTime] = useState('08:00');
  const [channelId, setChannelId] = useState('');
  if (set.data)
    return (
      <Notice tone="ok" variant="line">
        <NoticeTitle>{t('agents.morning.set', { name, time })}</NoticeTitle>
      </Notice>
    );
  return (
    <Panel title={t('agents.morning.title', { name })} heading={3}>
      <form
        onSubmit={(event) => {
          event.preventDefault();
          set.mutate({
            agentId,
            name: t('agents.morning.workflow', { name }),
            instruction: t('agents.morning.instruction'),
            time,
            timeZone: zone,
            channelId,
          });
        }}
      >
        <Stack variant="form">
          <p className="hint">{t('agents.morning.intro', { name })}</p>
          <TextField
            id={`${id}-time`}
            label={t('agents.morning.time')}
            type="time"
            value={time}
            required
            onChange={(event) => {
              setTime(event.target.value);
            }}
          />
          <ChannelField
            id={`${id}-channel`}
            label={t('agents.morning.channel')}
            value={channelId}
            onChange={setChannelId}
          />
          <div>
            <Button type="submit" loading={set.isPending}>
              {t('agents.morning.setUp')}
            </Button>
          </div>
          <ErrorText error={set.error} invalid={t('agents.morning.invalid')} />
        </Stack>
      </form>
    </Panel>
  );
}
