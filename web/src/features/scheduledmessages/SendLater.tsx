// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, toast } from '@data-insights-ai/ui';
import { useNavigate } from '@tanstack/react-router';
import { Clock, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { sameAccount } from '../identity';
import { useTimeZone } from '../people';
import { useListTime } from '../people/preferences';

import type { ComposerContext, ComposerView } from '../slots';
import { useScheduleMessage } from './queries';
import { ToolButton, useToolDone } from '../../ui/composerTools';
import { sendPresets, WhenMenu } from '../../ui/when';
import { readKept, useKeptState } from '../../ui/keptState';
import '../chat/chat.css';

/**
 * Sending later, as Slack and Telegram have it: a time chosen in the "+"
 * ("Send later…") or straight from Send with a right-click or a long
 * press waits as a chip above the text, and Send turns into a clock,
 * Schedule, which schedules the draft for then. × on the chip sends now
 * again. The draft's files go with it; the server keeps them until then.
 */
export function useSendLater(context: ComposerContext): ComposerView {
  const { t } = useTranslation();
  const zone = useTimeZone();
  const listTime = useListTime();
  const navigate = useNavigate();
  const schedule = useScheduleMessage();
  // Kept beyond the composer, which the phone and desk layouts mount anew.
  const key = `sendAt:${context.channelId}:${context.threadRootId ?? ''}`;
  const [at, setAt] = useKeptState<Date>(key);
  const menu = {
    zone,
    label: t('schedule.sendLater.title'),
    dialogTitle: t('schedule.sendLater.title'),
    presets: sendPresets,
    onPick: setAt,
  };
  const send = async (at: Date, draft: { markdown: string; attachmentIds: string[] }) => {
    const scheduled = schedule.mutateAsync({
      channelId: context.channelId,
      markdown: draft.markdown,
      ...(draft.attachmentIds.length > 0 ? { attachmentIds: draft.attachmentIds } : {}),
      sendAt: at.toISOString(),
      ...(context.threadRootId === undefined
        ? {}
        : { threadRootId: context.threadRootId, alsoInChannel: context.alsoInChannel }),
      ...(context.priority ? { priority: context.priority } : {}),
    });
    await sameAccount(scheduled);
    toast({
      title: t('schedule.sendLater.done', { when: listTime(at) }),
      action: {
        label: t('schedule.sendLater.view'),
        onClick: () => void navigate({ to: '/scheduled' }),
      },
    });
  };
  return {
    onClear: () => {
      setAt(undefined);
    },
    restore: () => () => {
      if (at && readKept(key) === undefined) setAt(at);
    },
    button: () => <SendLaterTool menu={menu} />,
    buttonOrder: 20,
    ...(at && {
      chip: () => (
        <LaterChip
          when={listTime(at)}
          onClear={() => {
            setAt(undefined);
          }}
        />
      ),
      sendAs: {
        label: t('schedule.sendLater.schedule'),
        icon: <Clock aria-hidden />,
        send: (draft) => send(at, draft),
      },
    }),
    sendMenu: ({ open, onOpenChange, trigger, anchor }) => (
      <WhenMenu
        {...menu}
        open={open}
        onOpenChange={onOpenChange}
        trigger={trigger}
        anchor={anchor}
      />
    ),
  };
}

/** "Send later…" in the "+": the times, which close it once one is picked. */
function SendLaterTool({ menu }: { menu: Omit<Parameters<typeof WhenMenu>[0], 'trigger'> }) {
  const { t } = useTranslation();
  const done = useToolDone();
  return (
    <WhenMenu
      {...menu}
      onPick={(at) => {
        menu.onPick(at);
        done();
      }}
      trigger={(props) => (
        <ToolButton
          {...props}
          label={t('schedule.sendLater.button')}
          icon={<Clock aria-hidden />}
        />
      )}
    />
  );
}

/** The time chosen, above the text, with × to send now again. */
function LaterChip({ when, onClear }: { when: string; onClear: () => void }) {
  const { t } = useTranslation();
  return (
    <p className="att-chip composer-chip is-later">
      <Clock className="att-chip-icon" aria-hidden />
      <span>{t('schedule.sendLater.chip', { when })}</span>
      <Button
        type="button"
        variant="ghost"
        size="sm"
        iconOnly
        aria-label={t('schedule.sendLater.clear')}
        title={t('schedule.sendLater.clear')}
        onClick={onClear}
      >
        <X aria-hidden />
      </Button>
    </p>
  );
}
