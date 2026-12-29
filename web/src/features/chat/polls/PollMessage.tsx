// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, ConfirmDialog, Notice, NoticeBody, NoticeTitle } from '@data-insights-ai/ui';
import { type RefObject, useEffect, useId, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { saysError } from '../../../ui/failedChanges';
import { useMe } from '../../identity';
import { useListTime } from '../../people/preferences';
import { type Message, useChannel } from '..';
import { type Interaction, useAnswerInteraction } from '../forms';
import { PollChoices } from './PollChoices';
import { type Poll, useClosePoll, useVotes } from './pollQueries';
import { useResultChanges } from './results';
import '../chat.css';
import './polls.css';

/** A voter's choice on an open ballot. */
type Chosen = { userId: string; values: { choice?: { selected?: string[] } } };

/** A request a poll makes, as a mutation's result offers it. */
interface Request<V> {
  mutate: (variables: V, options?: { onSuccess?: () => void; onError?: () => void }) => void;
  isPending: boolean;
  error: Error | null;
}

/**
 * Where a poll's state and requests come from: the server's poll of a
 * plain channel (PollMessage), or a sealed poll that members' devices
 * tally in an end-to-end encrypted one (the encryption feature).
 */
export interface PollWiring {
  question: string;
  /** When it closed; absent while it takes votes. */
  closedAt: string | undefined;
  /** Whether the caller may cast a first vote now. */
  canVote: boolean;
  vote: Request<{ choice: string[]; replace: boolean }>;
  /** Absent for a poll that closes only at its time. */
  close?: Request<undefined>;
  /** Who chose what, on an open ballot. */
  votes: readonly Chosen[] | undefined;
  /** What the status line says of the count, where not the server's. */
  counted?: readonly string[];
  /** What the status line says beyond the vote and the count. */
  notes?: readonly string[];
  /** A code to compare, beside the status line: a screen reader would read
   * all its digits at each change there. */
  code?: string | undefined;
}

type Frame = { message: Message; poll: Poll; wiring: PollWiring };

/** A poll of a plain channel, as the server keeps and counts it. */
export function PollMessage({
  message,
  interaction,
  poll,
  author,
}: {
  message: Message;
  interaction: Interaction;
  poll: Poll;
  author: string;
}) {
  const answer = useAnswerInteraction(message);
  const close = useClosePoll(message);
  const openBallot = poll.ballot === 'open';
  const votes = useVotes(message, openBallot && poll.voters > 0);
  const { components } = interaction.ui;
  const action = components.find((c) => c.component === 'Button')?.action ?? 'vote';
  const wiring: PollWiring = {
    question: components.find((c) => c.name === 'choice')?.label ?? message.markdown,
    closedAt: interaction.closedAt,
    canVote: interaction.canAnswer,
    vote: {
      mutate: ({ choice, replace }, options) => {
        answer.mutate({ action, values: { choice: { selected: choice } }, replace }, options);
      },
      isPending: answer.isPending,
      error: answer.error,
    },
    close,
    votes: openBallot ? votes.data : undefined,
  };
  return <PollView message={message} poll={poll} author={author} wiring={wiring} />;
}

/**
 * A poll (docs/explanation/documents-and-polls.md, "Polls"): its options to vote on, a changeable vote
 * to change, the results as far as its ballot shows them, and closing for
 * its sender and the channel's owners. Results refetch on the poll's
 * events (interaction.answered, poll.closed); the status line says
 * politely what changed.
 */
export function PollView({ author, ...frame }: Frame & { author: string }) {
  const { poll, wiring } = frame;
  const { t } = useTranslation();
  const name = useId();
  // A vote takes away the button that had the focus (Vote on a final
  // poll) or disables it (Change vote, until another choice): the poll as
  // a whole takes the focus then, not the page. Closing does too
  // (useFocusOnClosing).
  const whole = useRef<HTMLDivElement>(null);
  const vote = useVote(frame, () => {
    whole.current?.focus();
  });
  const closedHere = useRef(false);
  const markClosedHere = (here: boolean) => {
    closedHere.current = here;
  };
  useFocusOnClosing(whole, wiring.closedAt !== undefined, closedHere);
  const changes = useResultChanges(poll);
  return (
    <div
      ref={whole}
      className="msg-form poll"
      role="group"
      aria-label={t('chat.poll.label', { name: author })}
      tabIndex={-1}
    >
      {poll.linkable === true && (
        <Notice variant="line">
          <NoticeTitle>{t('chat.poll.anonymous')}</NoticeTitle>
          <NoticeBody>{t('chat.poll.linkable')}</NoticeBody>
        </Notice>
      )}
      <form
        id={name}
        onSubmit={(e) => {
          e.preventDefault();
          vote.submit();
        }}
      >
        <PollChoices
          poll={poll}
          question={wiring.question}
          name={name}
          chosen={vote.chosen}
          onChoose={vote.choose}
          disabled={!vote.may || vote.pending}
          hint={poll.votes === 'final' && vote.may ? t('chat.poll.finalHint') : ''}
          votes={wiring.votes}
        />
      </form>
      {/* Outside the form: closing asks in a dialog, whose own form would
          submit the vote. Vote names the form it submits. */}
      <PollActions frame={frame} formId={name} vote={vote} markClosedHere={markClosedHere} />
      <PollWhen closedAt={wiring.closedAt} poll={poll} />
      <p className="poll-status" role="status">
        {[...statusLines(t, frame, vote), changes].filter(Boolean).join(' ')}
      </p>
      {wiring.code !== undefined && <p className="poll-when">{wiring.code}</p>}
      <ErrorText
        error={vote.error}
        conflict={t('chat.poll.conflict')}
        forbidden={t('chat.poll.forbidden')}
      />
    </div>
  );
}

type Vote = ReturnType<typeof useVote>;

/** The caller's vote: what they chose, whether they may vote now and
 * whether their choice differs from the vote they cast. A first vote or a
 * changed one, by the poll's form's button. */
function useVote({ poll, wiring }: Frame, onVoted: () => void) {
  const answer = wiring.vote;
  const [picked, setPicked] = useState<string[] | undefined>(undefined);
  const chosen = picked ?? poll.myChoice ?? [];
  const mine = poll.myChoice ?? [];
  const unchanged =
    chosen.length === 0 || (chosen.length === mine.length && chosen.every((v) => mine.includes(v)));
  return {
    chosen,
    choose: setPicked,
    unchanged,
    may: wiring.closedAt === undefined && (wiring.canVote || poll.canChange),
    pending: answer.isPending,
    error: answer.error,
    submit: () => {
      if (unchanged) return;
      answer.mutate(
        { choice: chosen, replace: poll.voted },
        {
          onSuccess: () => {
            setPicked(undefined);
            onVoted();
          },
        },
      );
    },
  };
}

/** Vote or Change vote while the caller may, and Close poll for its
 * sender and the channel's owners while it is open and the channel is
 * not archived (the server refuses a change there). */
function PollActions({
  frame,
  formId,
  vote,
  markClosedHere,
}: {
  frame: Frame;
  formId: string;
  vote: Vote;
  markClosedHere: (here: boolean) => void;
}) {
  const { t } = useTranslation();
  const me = useMe().data;
  const channel = useChannel(frame.message.channelId).data;
  const { close } = frame.wiring;
  const closer =
    close !== undefined &&
    frame.wiring.closedAt === undefined &&
    channel !== undefined &&
    !channel.archived &&
    (frame.message.authorId === me?.id || channel.role === 'owner');
  return (
    <div className="poll-actions">
      {vote.may && (
        <Button
          type="submit"
          form={formId}
          size="sm"
          disabled={vote.unchanged}
          loading={vote.pending}
        >
          {frame.poll.voted ? t('chat.poll.change') : t('chat.poll.vote')}
        </Button>
      )}
      {closer && <ClosePoll close={close} poll={frame.poll} markClosedHere={markClosedHere} />}
    </div>
  );
}

type T = ReturnType<typeof useTranslation>['t'];

/** Where the poll stands for the caller: their vote, how many voted as
 * far as the ballot shows it, and whether it is closed. */
function statusLines(t: T, { wiring, poll }: Frame, vote: Vote): string[] {
  const closed = wiring.closedAt !== undefined;
  const lines: string[] = [];
  if (vote.pending) lines.push(t('chat.poll.sending'));
  if (poll.voted) {
    const mine = poll.options.filter((o) => poll.myChoice?.includes(o.value));
    lines.push(
      mine.length > 0
        ? t('chat.poll.mine', { choices: mine.map((o) => o.label).join(', ') })
        : t('chat.poll.voted'),
    );
    if (poll.votes === 'final') lines.push(t('chat.poll.final'));
  }
  lines.push(...(wiring.counted ?? countLines(t, poll, closed)), ...(wiring.notes ?? []));
  if (closed) lines.push(t('chat.poll.closed'));
  else if (!vote.may && !poll.voted) lines.push(t('chat.poll.readOnly'));
  return lines;
}

/** How many voted, as far as the ballot shows it. */
function countLines(t: T, poll: Poll, closed: boolean): string[] {
  if (poll.ballot !== 'open' && !closed) return [t('chat.poll.hiddenUntilClosed')];
  const few = closed && !poll.countsShown && poll.voters > 0;
  return [
    t('chat.poll.voters', { count: poll.voters }),
    ...(few ? [t('chat.poll.fewVoters')] : []),
  ];
}

/** When the poll closes by itself, or closed. */
function PollWhen({ closedAt, poll }: { closedAt: string | undefined; poll: Poll }) {
  const { t } = useTranslation();
  const listTime = useListTime();
  const at = closedAt ?? poll.closesAt;
  if (at === undefined) return null;
  return (
    <p className="poll-when">
      {t(closedAt === undefined ? 'chat.poll.closes' : 'chat.poll.closedAt')}{' '}
      <time dateTime={at}>{listTime(at)}</time>
    </p>
  );
}

/** Close poll, which asks first: nobody votes afterwards. markClosedHere
 * marks that this browser closes it, so the poll may take the focus. */
function ClosePoll({
  close,
  poll,
  markClosedHere,
}: {
  close: NonNullable<PollWiring['close']>;
  poll: Poll;
  markClosedHere: (here: boolean) => void;
}) {
  const { t } = useTranslation();
  const [asking, setAsking] = useState(false);
  const consequences = [
    ...(poll.recordsDecision ? [t('chat.poll.closeRecords')] : []),
    ...(poll.ballot === 'anonymous' ? [t('chat.poll.closeAnonymous')] : []),
  ];
  saysError(close.error);
  return (
    <>
      <Button
        type="button"
        variant="secondary"
        size="sm"
        onClick={() => {
          setAsking(true);
        }}
      >
        {t('chat.poll.close')}
      </Button>
      <ConfirmDialog
        open={asking}
        tone="neutral"
        title={t('chat.poll.closeTitle')}
        body={t('chat.poll.closeBody')}
        consequences={consequences}
        confirmLabel={t('chat.poll.close')}
        cancelLabel={t('ui.cancel')}
        busy={close.isPending}
        {...(close.error ? { error: t('chat.poll.closeFailed') } : {})}
        onConfirm={() => {
          // Set before the request: the closed poll may render (from the
          // cache or a realtime event) before onSuccess, taking this
          // button and the dialog with it, and the focus to the page.
          markClosedHere(true);
          close.mutate(undefined, {
            onSuccess: () => {
              setAsking(false);
            },
            onError: () => {
              markClosedHere(false);
            },
          });
        }}
        onClose={() => {
          setAsking(false);
        }}
      />
    </>
  );
}

/**
 * Hands the focus to the poll when it closes and the focus fell to the
 * page: Close poll goes once the poll is closed, and the closing's
 * dialog, modal while it is open (the page behind inert), gives the focus
 * back to that button as it closes. So the poll takes it a frame after the
 * dialog went. From the page only when this browser closed it: closed by
 * someone else or by its time, a mouse user's focus is often on the page
 * while they read elsewhere, and neither the focus nor the view may jump.
 * Focus inside the poll, whose controls went, moves without scrolling.
 */
function useFocusOnClosing(
  whole: RefObject<HTMLDivElement | null>,
  closed: boolean,
  closedHere: RefObject<boolean>,
) {
  const wasOpen = useRef(!closed);
  useEffect(() => {
    const closing = closed && wasOpen.current;
    wasOpen.current = !closed;
    if (!closing) return;
    const frame = requestAnimationFrame(() => {
      const at = document.activeElement;
      const fell = at === null || at === document.body;
      if (fell && closedHere.current) whole.current?.focus();
      else if (at !== null && whole.current?.contains(at))
        whole.current.focus({ preventScroll: true });
    });
    return () => {
      cancelAnimationFrame(frame);
    };
  }, [closed, whole, closedHere]);
}
