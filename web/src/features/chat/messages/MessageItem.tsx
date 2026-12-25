// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, TextLink } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { regional } from '../../../i18n/regional';
import { AnswerBody, answerOpen, NotAskedNotice } from '../answers';
import { useClock } from '../../people/preferences';
import { useTimeZone } from '../../people';
import { sameDay, zoned } from '../../../ui/when';
import { Reactions } from '../reactions';
import { EditForm } from '../composer';
import { InteractiveMessage } from '../forms';
import { PollMessage } from '../polls';
import { Markdown } from '../markdown';
import { PersonaAvatar } from './PersonaAvatar';
import { AutomationBadge, KindBadge, OriginBadge } from './AuthorBadges';
import { MessageCards } from './MessageCards';
import { MessageActions, useMessageGestures } from '../actions';
import { MessageMarks } from './MessageMarks';
import { QuoteSource } from './QuoteSource';
import { StatusMark, WithPresence, usePerson } from '../presence';
import { type Message, MessageParts, useSealing } from '..';
import { slot } from '../../slots';
import { useMe } from '../../identity';
import { Acknowledgements, PriorityMark } from '../priority';
import { Avatar, ProfileCard } from '../../people/profile';
import { avatarOf, type Person, usePeople } from '../../people/directory';
import '../chat.css';
import './messages.css';

/** A message's author (from the directory) and time as shown, in the
 * workspace's time zone, and the label that names it. */
export function useMessageNaming(message: Message) {
  const { t, i18n } = useTranslation();
  const person = usePeople()(message.authorId);
  const clock = useClock();
  const timeZone = useTimeZone();
  // A message from a shared channel's other side names its author there;
  // the account it is posted as names that workspace. A webhook's message
  // may name the name it posts under.
  const author = message.persona
    ? message.persona.name
    : message.origin
      ? message.origin.authorName || t('chat.message.removedAuthor')
      : person.displayName;
  const time = new Date(message.createdAt).toLocaleTimeString(regional(i18n.language), {
    hour: '2-digit',
    minute: '2-digit',
    ...zoned(timeZone),
    ...clock,
  });
  const key = message.automation
    ? 'chat.message.automationLabel'
    : message.authorKind === 'agent'
      ? 'chat.message.agentLabel'
      : 'chat.message.label';
  const workflow = message.automation?.workflowName;
  return { person, author, time, label: t(key, { name: author, time, workflow }) };
}

/** One message: its author and time unless it continues their group, the
 * text as Markdown, its reactions, its thread and the actions on hover or
 * focus.
 * `onOpenThread` is absent inside a thread, which has no threads of its own.
 * A list item that names itself; `as="div"` inside the feed's article,
 * which carries the name. */
export function MessageItem({
  message,
  mine,
  continued,
  onOpenThread,
  as = 'li',
  editing: lifted,
  onEditing,
}: {
  message: Message;
  mine: boolean;
  continued: boolean;
  onOpenThread?: (rootId: string) => void;
  as?: 'li' | 'div';
  /** Whether it is being edited, when the list keeps that (the feed does,
   * so a draft survives scrolling); else the message keeps it itself. */
  editing?: boolean;
  onEditing?: (on: boolean) => void;
}) {
  const { person, author, time, label } = useMessageNaming(message);
  const [editing, setEditing] = useEditState(lifted, onEditing);
  const root = message.threadRootId;
  const Root = as;
  const answering = answerOpen(message.answer);
  const [sheet, setSheet] = useState(false);
  const actionable = !message.deleted && !editing;
  const { press, reply, arrow } = useMessageGestures({
    id: message.id,
    onOpenThread: root === undefined ? onOpenThread : undefined,
    setSheet,
    enabled: actionable,
  });

  return (
    <Root
      className={rowClass(continued, sheet)}
      {...press}
      // Out of the tab order; a row of the feed is focusable itself. On a
      // touch screen a long press opens the action sheet, and the message
      // stays highlighted while it is open (is-held, styles.css).
      {...(as === 'li' && {
        'aria-label': label,
        'aria-busy': answering || undefined,
        tabIndex: -1,
      })}
    >
      {arrow}
      <Gutter message={message} continued={continued} person={person} time={time} />
      <div className="msg-body">
        <MessageMarks message={message} />
        <Head message={message} author={author} time={time} continued={continued} />
        {root !== undefined && onOpenThread && (
          <RepliedTo
            onOpen={() => {
              onOpenThread(root);
            }}
          />
        )}
        <Text
          message={message}
          author={author}
          editing={editing}
          onDone={() => {
            setEditing(false);
          }}
        />
        <Extras message={message} mine={mine} author={author} />
        {onOpenThread && message.replyCount > 0 && (
          <ThreadSummary message={message} onOpen={onOpenThread} />
        )}
      </div>
      {actionable && (
        <MessageActions
          sheet={{ open: sheet, set: setSheet }}
          message={message}
          mine={mine && !answering}
          onEdit={() => {
            setEditing(true);
          }}
          {...(reply ? { onOpenThread: reply } : {})}
        />
      )}
    </Root>
  );
}

/** A message's classes: continuing its author's group, held by a long
 * press while its action sheet is open. */
function rowClass(continued: boolean, held: boolean): string {
  return ['msg', continued && 'is-continued', held && 'is-held'].filter(Boolean).join(' ');
}

/** Editing kept by the list when it passes `lifted`, else here. */
function useEditState(
  lifted: boolean | undefined,
  onEditing: ((on: boolean) => void) | undefined,
): [boolean, (on: boolean) => void] {
  const [own, setOwn] = useState(false);
  return [lifted ?? own, onEditing ?? setOwn];
}

/** The avatar beside a group's first message, the time beside the rest. */
function Gutter({
  message,
  continued,
  person,
  time,
}: {
  message: Message;
  continued: boolean;
  person: Person;
  time: string;
}) {
  const { t } = useTranslation();
  const author = person.displayName;
  return (
    <div className="msg-gutter">
      {continued ? (
        <time className="msg-time-quiet" dateTime={message.createdAt}>
          {time}
        </time>
      ) : message.persona ? (
        <PersonaAvatar persona={message.persona} />
      ) : (
        <WithPresence userId={message.authorId}>
          <ProfileCard userId={message.authorId} name={author} quiet>
            <Avatar {...avatarOf(person)} alt={t('profile.cardOf', { name: author })} />
          </ProfileCard>
        </WithPresence>
      )}
    </div>
  );
}

function RepliedTo({ onOpen }: { onOpen: () => void }) {
  const { t } = useTranslation();
  return (
    <p className="msg-context">
      <TextLink quiet onClick={onOpen}>
        {t('chat.thread.repliedTo')}
      </TextLink>
    </p>
  );
}

function Text({
  message,
  author,
  editing,
  onDone,
}: {
  message: Message;
  author: string;
  editing: boolean;
  onDone: () => void;
}) {
  const { t } = useTranslation();
  const sealing = useSealing(message.channelId);
  if (message.deleted) return <p className="msg-deleted">{t('chat.message.deleted')}</p>;
  // In an encrypted channel every message goes through the sealing, one
  // without ciphertext too: what the server says it holds is not shown,
  // nor while it is not known whether the channel is encrypted.
  if (sealing === 'sealed' || message.ciphertext !== undefined)
    return <SealedText message={message} />;
  if (sealing === 'unknown') return null;
  if (editing) return <EditForm message={message} onDone={onDone} />;
  if (message.answer)
    return (
      <>
        <MessageParts place="answer" message={message} />
        <AnswerBody
          id={message.id}
          channelId={message.channelId}
          createdAt={message.createdAt}
          author={author}
          answer={message.answer}
          text={message.markdown}
        />
      </>
    );
  return (
    <>
      {message.quote && <QuoteSource quote={message.quote} />}
      <Markdown id={message.id} text={message.markdown} />
      <MessageCards id={message.id} cards={message.cards} />
      {message.editedAt !== undefined && (
        <span className="msg-edited">{t('chat.message.edited')}</span>
      )}
      {message.imported && <span className="msg-edited">{t('chat.message.imported')}</span>}
    </>
  );
}

/** An end-to-end encrypted message, as this device opened it (ADR 0006). */
function SealedText({ message }: { message: Message }) {
  const { t } = useTranslation();
  const me = useMe().data?.id;
  const sealing = slot('sealing')[0];
  if (!sealing) return <p className="msg-deleted">{t('chat.message.sealed')}</p>;
  return <sealing.Body message={message} mine={message.authorId === me} />;
}

function ThreadSummary({ message, onOpen }: { message: Message; onOpen: (id: string) => void }) {
  const { t, i18n } = useTranslation();
  const clock = useClock();
  const timeZone = useTimeZone();
  const zone = zoned(timeZone);
  const last = message.lastReplyAt ? new Date(message.lastReplyAt) : undefined;
  return (
    <p className="msg-thread">
      <Button
        variant="link"
        onClick={() => {
          onOpen(message.id);
        }}
      >
        {t('chat.thread.replies', { count: message.replyCount })}
      </Button>
      {last && message.lastReplyAt && (
        <span className="msg-time">
          {t('chat.thread.lastReply')}{' '}
          <time dateTime={message.lastReplyAt}>
            {sameDay(last, new Date(), timeZone)
              ? last.toLocaleTimeString(regional(i18n.language), {
                  hour: '2-digit',
                  minute: '2-digit',
                  ...zone,
                  ...clock,
                })
              : last.toLocaleString(regional(i18n.language), {
                  dateStyle: 'short',
                  timeStyle: 'short',
                  ...zone,
                  ...clock,
                })}
          </time>
        </span>
      )}
    </p>
  );
}

/** What hangs off a message: what features put first (the reader's
 * translation of it), its files, its buttons and form, its reactions
 * and, at the caller's own, the assistants it did not ask. */
function Extras({ message, mine, author }: { message: Message; mine: boolean; author: string }) {
  // An encrypted message's files are in its sealed body; the rest would be
  // the server's word (ADR 0006), as long as the channel is not known.
  const sealing = useSealing(message.channelId);
  if (sealing === 'sealed' && !message.deleted)
    return (
      <>
        <MessageParts place="lead" message={message} sealed />
        <MessageParts place="extras" message={message} sealed />
      </>
    );
  if (sealing !== 'plain') return null;
  return (
    <>
      {!message.deleted && (
        <>
          <MessageParts place="lead" message={message} />
          <MessageParts place="extras" message={message} />
          {message.interaction?.poll ? (
            <PollMessage
              message={message}
              interaction={message.interaction}
              poll={message.interaction.poll}
              author={author}
            />
          ) : (
            message.interaction && (
              <InteractiveMessage
                message={message}
                interaction={message.interaction}
                author={author}
              />
            )
          )}
          <MessageParts place="end" message={message} mine={mine} />
        </>
      )}
      {!message.deleted && <Acknowledgements message={message} />}
      <Reactions message={message} />
      {mine && <NotAskedNotice message={message} />}
    </>
  );
}

/** The author, who opens their profile card, a badge for an app or an
 * assistant or for the author's own workflow that posted it, a priority, and the time above a group; a message that
 * continues the group shows it only for its priority. */
function Head({
  message,
  author,
  time,
  continued,
}: {
  message: Message;
  author: string;
  time: string;
  continued: boolean;
}) {
  const status = usePerson(message.authorId)?.status;
  if (continued && !message.priority) return null;
  return (
    <div className="msg-head">
      <ProfileCard userId={message.authorId} name={author}>
        <bdi className="msg-author">{author}</bdi>
      </ProfileCard>
      {status && <StatusMark status={status} />}{' '}
      {message.origin ? (
        <OriginBadge accountId={message.authorId} />
      ) : (
        <KindBadge kind={message.authorKind} authorId={message.authorId} />
      )}
      <AutomationBadge automation={message.automation} />
      <PriorityMark priority={message.priority} />
      <time className="msg-time" dateTime={message.createdAt}>
        {time}
      </time>
    </div>
  );
}
