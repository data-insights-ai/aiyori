// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Notice, NoticeTitle, toast } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { sameAccount } from '../identity';
import { useTimeZone } from '../people';
import { useListTime } from '../people/preferences';

import { parseRemind } from '../../ui/when';
import type { ComposerAction } from '../slots';
import { useCreateReminder } from './queries';

/** `/remind` in the composer: the composer's command path runs it for the
 * built-in command, and it sets a reminder through the API instead of
 * posting. */
export const remindAction: ComposerAction = function useRemindAction() {
  const { t } = useTranslation();
  const zone = useTimeZone();
  const listTime = useListTime();
  const reminder = useCreateReminder();
  const [badCommand, setBadCommand] = useState(false);
  /** Runs `/remind` with its arguments; `done` once the reminder is set. */
  const remind = (args: string, done: () => void) => {
    const parsed = parseRemind(args, new Date(), zone);
    setBadCommand(parsed === undefined);
    if (!parsed) return;
    // Also once the person looks elsewhere (mutate()'s own callbacks do not).
    sameAccount(
      reminder.mutateAsync({ text: parsed.text, remindAt: parsed.at.toISOString() }),
    ).then(
      () => {
        done();
        toast({ title: t('schedule.reminders.set', { when: listTime(parsed.at) }) });
      },
      () => undefined, // shown as the mutation's error
    );
  };
  return {
    busy: reminder.isPending,
    error: reminder.error,
    onClear: () => {
      setBadCommand(false);
    },
    localCommands: { remind },
    notes: badCommand && (
      <Notice variant="line" tone="danger">
        <NoticeTitle>{t('schedule.reminders.command')}</NoticeTitle>
      </Notice>
    ),
  };
};
