// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { MenuGroup, toast } from '@data-insights-ai/ui';
import { useNavigate } from '@tanstack/react-router';
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { useTimeZone } from '../people';
import { useListTime } from '../people/preferences';

import { saysError } from '../../ui/failedChanges';
import { useCreateReminder } from './queries';
import { remindPresets, WhenDialog, WhenItems } from '../../ui/when';

/** The "Remind" submenu of a message's "…" menu: in 30 minutes, 1 or 2
 * hours, tomorrow, or a custom time in a dialog the menu outlives. The receipt
 * says when. */
export function RemindMeItems({
  message,
  close,
  dialog,
}: {
  message: { id: string };
  close: () => void;
  dialog: (node: ReactNode) => void;
}) {
  const { t } = useTranslation();
  const zone = useTimeZone();
  const listTime = useListTime();
  const navigate = useNavigate();
  const remind = useCreateReminder();
  const label = t('schedule.reminders.remindMe');
  const group = t('schedule.reminders.remindFor');
  // The menu closes as a time is picked, and this part with it: a promise,
  // unlike mutate's callbacks, still says the result then.
  const pick = (at: Date) => {
    remind.mutateAsync({ messageId: message.id, remindAt: at.toISOString() }).then(
      () => {
        toast({
          title: t('schedule.reminders.set', { when: listTime(at) }),
          action: {
            label: t('schedule.reminders.toastAction'),
            onClick: () => void navigate({ to: '/reminders' }),
          },
        });
      },
      (error: unknown) => {
        saysError(error);
        toast({ title: t('schedule.reminders.failed') });
      },
    );
  };
  const now = new Date();
  return (
    <MenuGroup label={group}>
      <WhenItems
        presets={remindPresets(now, zone)}
        disabled={false}
        onPick={(at) => {
          close();
          pick(at);
        }}
        onChoose={() => {
          close();
          dialog(
            <WhenDialog
              zone={zone}
              title={label}
              initial={remindPresets(now, zone)[0]?.at ?? now}
              onClose={() => {
                dialog(undefined);
              }}
              onPick={(at) => {
                dialog(undefined);
                pick(at);
              }}
            />,
          );
        }}
      />
    </MenuGroup>
  );
}
