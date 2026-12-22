// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, EmptyState, Loading } from '@data-insights-ai/ui';
import type { VirtualItem } from '@tanstack/react-virtual';
import { type RefObject, useEffect, useMemo, useRef } from 'react';
import { useTranslation } from 'react-i18next';

import { regional } from '../../../i18n/regional';
import {
  type FeedRow,
  feedRowsOf,
  JumpToNewest,
  NewMessageAnnouncer,
  type Newer,
  type Older,
  useMessageFeed,
} from './feed';
import { SystemLine, useShownMessages, useSystemText } from './SystemLine';
import { dayLabel } from './grouping';
import { takeEditRequest, useEditRequest } from '../actions';
import { EditInView } from '../composer';
import { MessageItem, useMessageNaming } from './MessageItem';
import { JumpToUnread, NewMessagesLine } from './unread';
import { type Message, useReadingNewest } from '..';
import { answerOpen } from '../answers';
import { useTimeZone } from '../../people';
import './messages.css';

/** What a feed shows, and around what. */
type MessageListProps = {
  label: string;
  items: Message[];
  me: string;
  /** Shown instead of the feed while it has no message. */
  empty?: { title: string; body?: string };
  older?: Older;
  /** Pages after the loaded ones, when they start around a message. */
  newer?: Newer;
  target?: string | undefined;
  busy?: boolean;
  newLine?: Line | undefined;
  onOpenThread?: (rootId: string) => void;
  /** The composer beside it (`composerPlace`), whose up arrow edits here. */
  composer?: string;
  /** The conversation whose feed this is, so its alerts know whether its
   * newest message is in view (readsNewest); none for a thread. */
  reading?: string;
  lead?: Lead | undefined;
};

/**
 * Messages oldest first in their own scroll frame, grouped by author and
 * day, virtualized: only the rows in view (and the focused one) are in the
 * DOM, measured as they render. A WAI-ARIA feed of articles with one tab
 * stop; arrows, Page Up/Down, Home and End move between messages. New
 * messages from others are announced through a status region, since a
 * virtualized list cannot be a live region (every row scrolled into view
 * would be read). `target` names a message to jump to and highlight;
 * `busy` marks the feed while its pages are loading towards it. `newLine`
 * puts the "new messages" line into the article of the message `before`,
 * with a bar above the feed that jumps there until that message has been
 * in view.
 * `lead` is a thread's first message: the feed's first article once no
 * older page is left, with the count of replies under it, so it scrolls
 * with them.
 * `aria-posinset` counts from the oldest message loaded, so it shifts when
 * an older page loads; `aria-setsize` is -1 (unknown) while older pages
 * remain.
 */
export function MessageList({
  label,
  items,
  me,
  empty,
  older,
  target,
  busy = false,
  onOpenThread,
  newLine,
  newer,
  composer,
  reading,
  lead,
}: MessageListProps) {
  const rows = useFeedRows(items, older?.has === true ? undefined : lead);
  const frame = useRef<HTMLDivElement>(null);
  const { feed, place, loading } = useListFeed(frame, rows, { target, older, newer, newLine });
  const { virtualizer } = feed;
  useReadingNewest(reading, feed.atEnd && !newer?.has);
  useEditRequests(composer, rows, feed.edit);
  return (
    <div className="msg-view">
      {older && <FeedTop older={older} newLine={newLine} feed={feed} frame={frame} />}
      {items.length === 0 && empty !== undefined ? (
        <EmptyState title={empty.title} {...(empty.body ? { body: empty.body } : {})} />
      ) : (
        <div
          ref={frame}
          className="msg-frame"
          role="feed"
          aria-label={label}
          aria-busy={busy || loading}
          onScroll={feed.onScroll}
          onKeyDown={feed.onKeyDown}
        >
          <EditInView value={feed.editInView}>
            <div className="msg-sizer" style={{ blockSize: virtualizer.getTotalSize() }}>
              {virtualizer.getVirtualItems().map((item) => {
                const row = rows[item.index];
                return row ? (
                  <FeedArticle
                    key={item.key}
                    item={item}
                    row={row}
                    mine={row.message.authorId === me}
                    place={place}
                    targeted={item.index === feed.targetIndex}
                    unreadFrom={newLine?.before === row.key}
                    {...(item.index === 0 && older?.has === false && older.beginning
                      ? { beginning: older.beginning }
                      : {})}
                    measure={virtualizer.measureElement}
                    onFocus={feed.onFocusArticle}
                    editing={{ on: feed.editing === row.key, set: feed.setEditing }}
                    {...(onOpenThread && { onOpenThread })}
                  />
                ) : null;
              })}
            </div>
          </EditInView>
        </div>
      )}
      <FeedBottom newer={newer} feed={feed} />
      <NewMessageAnnouncer rows={rows} me={me} />
    </div>
  );
}

/** A thread's first message above its replies, and the divider under it
 * that counts them. */
type Lead = { message: Message; divider: string };

/** The feed's rows: the messages shown, after the lead when there is one,
 * which carries the divider; the first reply starts its own group under it. */
function useFeedRows(items: Message[], lead: Lead | undefined): FeedRow[] {
  const timeZone = useTimeZone();
  const shown = useShownMessages(items);
  return useMemo(() => {
    if (!lead) return feedRowsOf(shown, timeZone);
    const [head, first, ...rest] = feedRowsOf([lead.message, ...shown], timeZone);
    if (!head) return [];
    return [
      { ...head, after: lead.divider },
      ...(first ? [{ ...first, continued: false }] : []),
      ...rest,
    ];
  }, [lead, shown, timeZone]);
}

/** Where the "new messages" line goes (`useNewMessagesLine`), whether the
 * pages reach back to it, and the way to open them there. */
type Line = { before: string; loaded: boolean; reach: () => Promise<unknown> };

/** The feed's state for the list: where the tab stop is and how many
 * messages there are (-1 while pages remain either way), and whether a
 * page is loading. */
function useListFeed(
  frame: RefObject<HTMLDivElement | null>,
  rows: FeedRow[],
  {
    target,
    older,
    newer,
    newLine,
  }: {
    target: string | undefined;
    older?: Older | undefined;
    newer?: Newer | undefined;
    newLine?: Line | undefined;
  },
) {
  // Seen counts only where the line is the real first unread: with older
  // pages still to load, earlier unread messages are above it.
  const feed = useMessageFeed(frame, rows, {
    target,
    ...(older && { older }),
    ...(newer && { newer }),
    ...(newLine?.loaded && { watch: newLine.before }),
  });
  const pages = [older, newer];
  const more = pages.some((p) => p?.has);
  return {
    feed,
    place: { setsize: more ? -1 : rows.length, current: feed.currentIndex },
    loading: pages.some((p) => p?.loading),
  };
}

/** Below the feed: while the pages start around a message, newer ones
 * load as the reader nears the end or moves the focus to the last message
 * (no button); and the jump to the newest message. */
function FeedBottom({
  newer,
  feed,
}: {
  newer: Newer | undefined;
  feed: Pick<ReturnType<typeof useMessageFeed>, 'atEnd' | 'unseen' | 'jumpToNewest'>;
}) {
  const { t } = useTranslation();
  return (
    <>
      {newer && (
        <EdgeStatus
          edge={newer}
          side="end"
          loading={t('chat.channel.loadingNewer')}
          failed={t('chat.channel.newerFailed')}
        />
      )}
      <JumpToNewest
        hidden={feed.atEnd && !newer?.has}
        unseen={feed.unseen}
        onJump={feed.jumpToNewest}
      />
    </>
  );
}

/** Above the feed: the jump to the first unread message, until it has been
 * in view, and what the older messages do as they load. */
function FeedTop({
  older,
  newLine,
  feed,
  frame,
}: {
  older: Older;
  newLine: Line | undefined;
  /** Whether that message was in view, and the jump to it. */
  feed: Pick<ReturnType<typeof useMessageFeed>, 'watchedSeen' | 'show'>;
  /** The feed, whose tab stop (always rendered) takes focus when the bar
   * goes while it holds it; focused where it is, without scrolling. */
  frame: RefObject<HTMLDivElement | null>;
}) {
  const { t } = useTranslation();
  return (
    <>
      {newLine && (
        <JumpToUnread
          line={newLine}
          seen={feed.watchedSeen}
          onJump={(focus) => {
            feed.show(newLine.before, focus);
          }}
          onLeave={() => {
            frame.current
              ?.querySelector<HTMLElement>('article[tabindex="0"]')
              ?.focus({ preventScroll: true });
          }}
        />
      )}
      <EdgeStatus
        edge={older}
        side="start"
        loading={t('chat.channel.loadingOlder')}
        failed={t('chat.channel.olderFailed')}
      />
    </>
  );
}

/** A page loading at one end of the feed: a line over that end, so nothing
 * moves, and a status region, always there, that says it; a page that did
 * not arrive says so with "Try again" instead. */
function EdgeStatus({
  edge,
  side,
  loading,
  failed,
}: {
  edge: Older;
  side: 'start' | 'end';
  loading: string;
  failed: string;
}) {
  const { t } = useTranslation();
  return (
    <>
      {edge.loading && (
        <div className={`msg-edge is-${side}`} aria-hidden>
          <Loading shape="inline" delay={0} label={loading} />
        </div>
      )}
      {edge.failed && !edge.loading && (
        <p className={`msg-edge is-${side} is-failed`} role="alert">
          {failed}{' '}
          <Button variant="secondary" size="sm" onClick={edge.load}>
            {t('lists.retry')}
          </Button>
        </p>
      )}
      <p role="status" className="visually-hidden">
        {edge.loading ? loading : ''}
      </p>
    </>
  );
}

/** One row of the feed: an article at its measured place, with its day's
 * heading when it is the day's first message. */
function FeedArticle({
  item,
  row,
  mine,
  place,
  targeted,
  unreadFrom,
  beginning,
  measure,
  onFocus,
  editing,
  onOpenThread,
}: {
  item: VirtualItem;
  row: FeedRow;
  mine: boolean;
  place: { setsize: number; current: number };
  targeted: boolean;
  /** The first unread message: the "new messages" line goes above it. */
  unreadFrom: boolean;
  /** The mark that nothing is older, above the first message. */
  beginning?: string;
  measure: (el: Element | null) => void;
  onFocus: (key: string) => void;
  editing: { on: boolean; set: (key: string | undefined) => void };
  onOpenThread?: (rootId: string) => void;
}) {
  const { t, i18n } = useTranslation();
  const { label, time } = useMessageNaming(row.message);
  const systemText = useSystemText();
  const { system } = row.message;
  const timeZone = useTimeZone();
  const words = { today: t('chat.day.today'), yesterday: t('chat.day.yesterday') };
  return (
    <article
      ref={measure}
      data-index={item.index}
      data-key={row.key}
      className={targeted ? 'msg-article is-target' : 'msg-article'}
      style={{ transform: `translateY(${String(item.start)}px)` }}
      // A system line is named by what changed and when, as its line shows.
      aria-label={system ? t('chat.system.label', { text: systemText(row.message), time }) : label}
      // A feed's article is busy while it changes: an answer that streams.
      aria-busy={answerOpen(row.message.answer) || undefined}
      aria-posinset={item.index + 1}
      aria-setsize={place.setsize}
      tabIndex={item.index === place.current ? 0 : -1}
      onFocus={() => {
        onFocus(row.key);
      }}
    >
      {beginning && <p className="msg-beginning">{beginning}</p>}
      {row.day && (
        <div className="msg-day">
          <h2 className="msg-day-label">
            {dayLabel(row.day, new Date(), { language: regional(i18n.language), timeZone }, words)}
          </h2>
        </div>
      )}
      {unreadFrom && <NewMessagesLine />}
      {system ? (
        <SystemLine message={row.message} time={time} />
      ) : (
        <MessageItem
          as="div"
          message={row.message}
          mine={mine}
          continued={row.continued && !unreadFrom}
          editing={editing.on}
          onEditing={(on) => {
            editing.set(on ? row.key : undefined);
          }}
          {...(onOpenThread && { onOpenThread })}
        />
      )}
      {row.after !== undefined && <p className="msg-divider">{row.after}</p>}
    </article>
  );
}

/** Edits the message the composer at `place` asks for, once it is listed. */
function useEditRequests(place: string | undefined, rows: FeedRow[], edit: (key: string) => void) {
  const request = useEditRequest(place);
  const listed = request !== undefined && rows.some((r) => r.key === request);
  useEffect(() => {
    if (place === undefined || request === undefined || !listed) return;
    takeEditRequest(place);
    edit(request);
  }, [place, request, listed, edit]);
}
