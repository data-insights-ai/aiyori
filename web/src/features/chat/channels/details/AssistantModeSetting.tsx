// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Fact, FactList, Select } from '@data-insights-ai/ui';
import { Bot } from 'lucide-react';
import { useEffect, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useTimeZone } from '../../../people';
import { zoned } from '../../../../ui/when';

import { ErrorText } from '../../../../ui/ErrorText';
import { SettingsSection } from '../../../../ui/page/settings';
import { useClock } from '../../../people/preferences';
import { type Channel, useMembers } from '../..';
import { type ChannelChange, useUpdateChannel } from './settingsQueries';
import { usePersonLookup } from '../../../people/directory';
import './details.css';

/** The choice of the select: a mode, or observe mode with its observer. */
export function choiceOf(channel: Channel) {
  return channel.assistantMode === 'observe'
    ? `observe:${channel.observerId ?? ''}`
    : channel.assistantMode;
}

/** The change a choice makes, or undefined for none. */
export function assistantChange(choice: string): ChannelChange['assistant'] | undefined {
  const [mode, observerId] = choice.split(':');
  if (mode === 'observe' && observerId) return { mode, observerId };
  if (mode === 'off' || mode === 'mention') return { mode };
  return undefined;
}

/** What assistants do in the channel, in words, as its settings read it. */
export function useAssistantModeLabel(channel: Channel) {
  const { t } = useTranslation();
  const options = useObserverOptions(channel);
  if (channel.assistantMode !== 'observe') return t(`chat.assistantMode.${channel.assistantMode}`);
  const name = options.find((a) => a.id === channel.observerId)?.name ?? '';
  return t('chat.assistantMode.observe', { name });
}

/**
 * The choice of what assistants do in the channel, for admins: no AI at
 * all, answer mentions, or have one assistant member read every new
 * message (observe mode). One choice holds both the mode and the observer
 * ("observe:<id>"); the settings' Save applies it (WCAG 3.2.2). An
 * encrypted channel answers mentions only.
 */
export function AssistantModeField({
  channel,
  value,
  onChange,
}: {
  channel: Channel;
  value: string;
  onChange: (choice: string) => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const options = useObserverOptions(channel);
  return (
    <Select
      id={id}
      label={t('chat.assistantMode.label')}
      hint={t('chat.assistantMode.hint')}
      value={value}
      onChange={(event) => {
        onChange(event.target.value);
      }}
    >
      <option value="mention">{t('chat.assistantMode.mention')}</option>
      <option value="off">{t('chat.assistantMode.off')}</option>
      {options.map((a) => (
        <option key={a.id} value={`observe:${a.id}`}>
          {t('chat.assistantMode.observe', { name: a.name })}
        </option>
      ))}
    </Select>
  );
}

/** What assistants do in the channel, read first and changed with Edit,
 * for admins: the first of a channel's AI settings on its Agents tab. */
export function AssistantModeSection({ channel }: { channel: Channel }) {
  const { t } = useTranslation();
  const update = useUpdateChannel(channel.id);
  const label = useAssistantModeLabel(channel);
  const [choice, setChoice] = useState(choiceOf(channel));
  return (
    <SettingsSection
      title={t('chat.assistantMode.title')}
      facts={
        <>
          <FactList layout="stacked">
            <Fact label={t('chat.assistantMode.label')}>{label}</Fact>
          </FactList>
          <ResumeObserving channel={channel} />
        </>
      }
      onEdit={() => {
        setChoice(choiceOf(channel));
        update.reset();
      }}
      onSave={(done) => {
        const assistant = choice !== choiceOf(channel) ? assistantChange(choice) : undefined;
        update.mutate(assistant ? { assistant } : {}, { onSuccess: done });
      }}
      saving={update.isPending}
    >
      <AssistantModeField channel={channel} value={choice} onChange={setChoice} />
      <ErrorText error={update.error} />
    </SettingsSection>
  );
}

/** Ends a pause for billing at once, for an admin who fixed what could
 * not pay: setting the observer again, even unchanged, ends any pause. */
export function ResumeObserving({ channel }: { channel: Channel }) {
  const { t } = useTranslation();
  const update = useUpdateChannel(channel.id);
  const { observerId, observePauseReason: reason } = channel;
  const billing = reason === 'spendingLimit' || reason === 'billing';
  if (channel.assistantMode !== 'observe' || observerId === undefined || !billing) return null;
  if (channel.observePausedUntil === undefined) return null;
  return (
    <div>
      <Button
        type="button"
        variant="secondary"
        loading={update.isPending}
        onClick={() => {
          update.mutate({ assistant: { mode: 'observe', observerId } });
        }}
      >
        {t('chat.assistantMode.resume')}
      </Button>
      <ErrorText error={update.error} />
    </div>
  );
}

/** The assistants among the channel's members, by name, and the current
 * observer even when the directory does not list it. */
function useObserverOptions(channel: Channel) {
  const { t } = useTranslation();
  const lookup = usePersonLookup();
  const listed = (useMembers(channel.id).data ?? []).flatMap((m) => {
    const e = lookup(m.userId);
    return e?.kind === 'agent' && e.runtime === 'hosted' && !e.disabled
      ? [{ id: e.id, name: e.displayName }]
      : [];
  });
  const observer = channel.observerId;
  if (observer === undefined || listed.some((a) => a.id === observer)) return listed;
  return [...listed, { id: observer, name: t('chat.assistantMode.someAssistant') }];
}

/** Shows in the header that an assistant reads every new message here,
 * and why it is paused: until when after a cap of the hour, or that
 * billing refused it. The pause ends on its own: a timer redraws the pill
 * then, without asking the server. */
export function ObserverMark({ channel }: { channel: Channel }) {
  const { t, i18n } = useTranslation();
  const zone = useTimeZone();
  const clock = useClock();
  const lookup = usePersonLookup();
  const observer = channel.observerId ? lookup(channel.observerId) : undefined;
  const name = observer?.displayName ?? t('chat.assistantMode.someAssistant');
  const paused = usePausedUntil(channel.observePausedUntil);
  if (channel.assistantMode !== 'observe') return null;
  const time = paused?.toLocaleTimeString(i18n.language, {
    ...zoned(zone),
    hour: '2-digit',
    minute: '2-digit',
    ...clock,
  });
  const text = !paused
    ? t('chat.assistantMode.reading', { name })
    : channel.observePauseReason === 'spendingLimit'
      ? t('chat.assistantMode.pausedSpending', { name })
      : channel.observePauseReason === 'billing'
        ? t('chat.assistantMode.pausedBilling', { name })
        : t('chat.assistantMode.paused', { name, time });
  return (
    <span className={paused ? 'observer-mark is-paused' : 'observer-mark'}>
      <Bot aria-hidden />
      {text}
    </span>
  );
}

/** The end of a pause while it is ahead, undefined once it is over. */
function usePausedUntil(until: string | undefined): Date | undefined {
  // The pause that has ended; the server names only one that is ahead.
  const [over, setOver] = useState<string>();
  useEffect(() => {
    if (until === undefined) return;
    const timer = setTimeout(
      () => {
        setOver(until);
      },
      Math.max(new Date(until).getTime() - Date.now(), 0),
    );
    return () => {
      clearTimeout(timer);
    };
  }, [until]);
  return until === undefined || over === until ? undefined : new Date(until);
}
