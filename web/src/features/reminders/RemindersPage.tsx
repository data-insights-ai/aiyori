// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  EmptyState,
  EmptyStateIcon,
  Loading,
  Page,
  Panel,
  RecordActions,
  RecordCard,
  RecordDetail,
  TextField,
} from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { AlarmClock } from 'lucide-react';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useTimeZone } from '../people';
import { useListTime } from '../people/preferences';

import { usePageTitle } from '../../app/pageTitle';
import { ListPageHeader } from '../../ui/page/TopBar';
import { ErrorText } from '../../ui/ErrorText';
import { AssistantTasks } from '../assistant/tasks';
import { LoadMore } from '../../ui/lists/LoadMore';
import { messageLink, usePlaceName, useServerText } from '../chat';
import {
  type Reminder,
  useCompleteReminder,
  useCreateReminder,
  type ReminderMessages,
  useReminderMessages,
  useReminderPages,
  useUpdateReminder,
} from './queries';
import { remindPresets, WhenDialog, WhenMenu } from '../../ui/when';
import { useExcerpt } from '../chat/markdown';
import { useNames } from '../people/directory';
import { ConversationTopics } from '../../realtime/useTopic';

/** The person's reminders: the due ones first, to mark done or snooze,
 * then those still waiting, each list a page at a time. */
export function RemindersPage() {
  const { t } = useTranslation();
  const [creating, setCreating] = useState(false);
  usePageTitle(t('schedule.reminders.title'));
  return (
    <Page width="list">
      <ListPageHeader
        title={t('schedule.reminders.title')}
        lede={t('schedule.reminders.intro')}
        actions={
          <Button
            onClick={() => {
              setCreating(true);
            }}
          >
            {t('schedule.reminders.new')}
          </Button>
        }
        back={<Link to="/" />}
        backLabel={t('navigation.chats')}
      />
      <ReminderTopics />
      <ReminderList due />
      <ReminderList due={false} />
      <Panel title={t('schedule.agentTasks.title')}>
        <AssistantTasks />
      </Panel>
      {creating && (
        <NewReminder
          onClose={() => {
            setCreating(false);
          }}
        />
      )}
    </Page>
  );
}

/** Follows the conversations of the messages both lists show, the due
 * ones first, once for the page: each list on its own would follow up to
 * the page's bound, and together pass what a connection may subscribe to.
 * It reads the lists' own queries, so it costs no request. */
function ReminderTopics() {
  const due = useReminderMessages(useReminderPages(true).data?.pages.map((p) => p.items) ?? []);
  const upcoming = useReminderMessages(
    useReminderPages(false).data?.pages.map((p) => p.items) ?? [],
  );
  const ids = [...due.messages.values(), ...upcoming.messages.values()].map((m) => m.channelId);
  return <ConversationTopics ids={ids} />;
}

/** The due reminders or those still waiting, with the messages they are
 * about. */
function ReminderList({ due }: { due: boolean }) {
  const { t } = useTranslation();
  const list = useReminderPages(due);
  const pages = list.data?.pages.map((p) => p.items) ?? [];
  const messages = useReminderMessages(pages);
  const items = pages.flat();
  return (
    <Panel title={t(due ? 'schedule.reminders.due' : 'schedule.reminders.upcoming')}>
      <ErrorText error={list.error ?? messages.error} />
      {list.isPending && <Loading label={t('ui.loading')} />}
      {list.isSuccess && items.length === 0 && (
        <EmptyState
          title={t(due ? 'schedule.reminders.emptyDue' : 'schedule.reminders.emptyUpcoming')}
          body={t(due ? 'schedule.reminders.emptyDueBody' : 'schedule.reminders.emptyBody')}
        >
          {!due && (
            <EmptyStateIcon>
              <AlarmClock />
            </EmptyStateIcon>
          )}
        </EmptyState>
      )}
      {items.map((r) => (
        <ReminderItem key={r.id} reminder={r} messages={messages} />
      ))}
      <LoadMore list={list} shown={items.length} />
    </Panel>
  );
}

/** One reminder: its words or the message it is about, where and when,
 * and the ways to act on it. */
function ReminderItem({
  reminder: r,
  messages,
}: {
  reminder: Reminder;
  messages: ReminderMessages | undefined;
}) {
  const { t } = useTranslation();
  const zone = useTimeZone();
  const listTime = useListTime();
  const placeName = usePlaceName();
  const name = useNames();
  const { title, unavailable } = useReminderView(r, messages);
  const message = r.messageId ? messages?.messages.get(r.messageId) : undefined;
  const complete = useCompleteReminder();
  const snooze = useUpdateReminder();
  const time = r.due
    ? t('schedule.reminders.dueSince', {
        when: listTime(r.dueAt ?? r.remindAt),
      })
    : t('schedule.reminders.at', { when: listTime(r.remindAt) });
  const where = r.channelId
    ? `${t('schedule.reminders.about', { place: placeName(r.channelId) })} · `
    : '';
  const setBy = r.setBy ? ` · ${t('schedule.reminders.setBy', { name: name(r.setBy) })}` : '';
  return (
    <RecordCard layout="row" title={title}>
      <RecordDetail>
        {(unavailable ? `${t('schedule.reminders.messageGone')} · ${time}` : where + time) + setBy}
      </RecordDetail>
      <RecordActions>
        {r.messageId && !unavailable && (
          <Button
            variant="ghost"
            size="sm"
            render={
              message ? (
                <Link {...messageLink(message)} />
              ) : (
                <Link to="/messages/$messageId" params={{ messageId: r.messageId }} />
              )
            }
          >
            {t('schedule.reminders.open')}
          </Button>
        )}
        <WhenMenu
          zone={zone}
          label={t('schedule.reminders.snooze')}
          dialogTitle={t('schedule.reminders.snooze')}
          presets={remindPresets}
          trigger={(props) => (
            <Button {...props} variant="ghost" size="sm" loading={snooze.isPending}>
              {t('schedule.reminders.snooze')}
            </Button>
          )}
          onPick={(at) => {
            snooze.mutate({ id: r.id, remindAt: at.toISOString() });
          }}
        />
        <Button
          // One filled button per view (the design system): never one per row.
          variant="secondary"
          size="sm"
          loading={complete.isPending}
          onClick={() => {
            complete.mutate(r.id);
          }}
        >
          {t('schedule.reminders.done')}
        </Button>
      </RecordActions>
    </RecordCard>
  );
}

/** A reminder's title, the person's words, else the start of the
 * message, and whether its message is unavailable, as the page's one read
 * of the messages says. An unavailable message shows neither its place
 * nor a link to it. */
function useReminderView(
  reminder: Reminder,
  messages: ReminderMessages | undefined,
): { title: string; unavailable: boolean } {
  const { t } = useTranslation();
  const excerpt = useExcerpt();
  const id = reminder.messageId;
  const unavailable = id !== undefined && messages?.unavailable.has(id) === true;
  const said = useServerText(
    reminder.channelId ?? '',
    (id && messages?.messages.get(id)?.markdown) ?? '…',
  );
  if (reminder.text) return { title: excerpt(reminder.text), unavailable };
  if (unavailable) return { title: t('schedule.reminders.unavailable'), unavailable };
  return { title: excerpt(said || '…'), unavailable };
}

/** A plain reminder: what, then when. */
function NewReminder({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation();
  const zone = useTimeZone();
  const id = useId();
  const create = useCreateReminder();
  const [initial] = useState(() => remindPresets(new Date(), zone)[1]?.at ?? new Date());
  const [text, setText] = useState('');
  return (
    <WhenDialog
      zone={zone}
      title={t('schedule.reminders.new')}
      initial={initial}
      submitLabel={t('schedule.reminders.create')}
      busy={create.isPending}
      error={<ErrorText error={create.error} />}
      onClose={onClose}
      onPick={(at) => {
        create.mutate({ text, remindAt: at.toISOString() }, { onSuccess: onClose });
      }}
    >
      <TextField
        id={id}
        label={t('schedule.reminders.text')}
        value={text}
        maxLength={1000}
        required
        onChange={(event) => {
          setText(event.target.value);
        }}
      />
    </WhenDialog>
  );
}
