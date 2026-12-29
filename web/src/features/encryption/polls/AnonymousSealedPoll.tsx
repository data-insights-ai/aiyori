// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Notice, NoticeBody, NoticeTitle } from '@data-insights-ai/ui';
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { type Message, useMyChannels } from '../../chat';
import { type Poll, PollView, type PollWiring } from '../../chat/polls';
import { useNames } from '../../people/directory';
import type { Count, MyVote, Payload } from '../crypto';
import { useCount, useMyVote, usePollCode, useVoteAnonymously } from './anonymousQueries';
import { usePassed } from './passed';

type SealedView = NonNullable<Message['sealedPoll']>;
type Content = NonNullable<Payload['poll']>;
type Terms = NonNullable<Content['anonymous']>;
type T = ReturnType<typeof useTranslation>['t'];

/** Whether the server describes the poll as its sender sealed it. A server
 * that calls it open would collect the votes under their voters' names. */
function agrees(sealed: SealedView, terms: Terms | undefined): terms is Terms {
  return (
    terms !== undefined &&
    sealed.ballot === 'anonymous' &&
    sealed.votes === terms.votes &&
    sealed.closesAt !== undefined &&
    Date.parse(sealed.closesAt) === Date.parse(terms.closesAt)
  );
}

/** What the member's own vote comes to, beyond the choice. */
function voteLines(t: T, mine: MyVote | undefined, sealed: SealedView, closed: boolean): string[] {
  if (!mine) return [];
  if (mine.state === 'none' && sealed.voted) {
    const changes = !closed && sealed.votes === 'changeable';
    return [
      t('encryption.poll.anonymous.elsewhere'),
      ...(changes ? [t('encryption.poll.anonymous.onlyThere')] : []),
    ];
  }
  if (mine.state === 'none' || mine.state === 'sent') return [];
  if (closed && (mine.state === 'cannot' || mine.state === 'unfinished')) return [];
  return [t(`encryption.poll.anonymous.${mine.state}`)];
}

/** The code by which members see that their devices counted the same box;
 * of an open poll, and one with too few votes, the code by which they see
 * that they were shown the same one. */
function codeLine(t: T, count: Count | undefined, pollCode: string | undefined) {
  if (count && 'code' in count && count.state !== 'few')
    return t('encryption.poll.anonymous.code', { code: count.code });
  const code = count?.state === 'few' ? count.code : pollCode;
  return code && t('encryption.poll.anonymous.pollCode', { code });
}

/** What the count comes to: how many voted and what it left out. */
function countLines(t: T, count: Count | undefined, closed: boolean): string[] {
  if (!closed) return [t('chat.poll.hiddenUntilClosed')];
  if (!count) return [t('encryption.poll.anonymous.counting')];
  if (count.state === 'few')
    return [t('chat.poll.fewVoters'), t('encryption.poll.anonymous.fewSplit')];
  if (count.state === 'closed') return [t('encryption.poll.anonymous.cannotCount')];
  if (count.state !== 'counted') return []; // Doubts says why

  return [
    t('chat.poll.voters', { count: count.ballots }),
    ...(count.spoiled ? [t('encryption.poll.anonymous.spoiled', { count: count.spoiled })] : []),
  ];
}

/** The poll as PollView shows it. */
function pollOf(
  content: Content,
  terms: Terms,
  count: Count | undefined,
  { choice, canChange }: { choice: string[]; canChange: boolean },
): Poll {
  const counted = count?.state === 'counted' ? count : undefined;
  return {
    options: content.options.map((label, i) => ({
      value: String(i + 1),
      label,
      votes: counted?.votes[String(i + 1)] ?? 0,
    })),
    multiple: content.multiple,
    closesAt: terms.closesAt,
    votes: terms.votes,
    ballot: 'anonymous',
    recordsDecision: false,
    voters: counted?.ballots ?? 0,
    voted: choice.length > 0,
    ...(choice.length > 0 ? { myChoice: choice } : {}),
    canChange,
    countsShown: counted !== undefined,
  };
}

function Warning({ title, body }: { title: string; body: string }) {
  return (
    <Notice variant="line" tone="warn">
      <NoticeTitle>{title}</NoticeTitle>
      <NoticeBody>{body}</NoticeBody>
    </Notice>
  );
}

/**
 * An anonymous poll of an end-to-end encrypted channel (docs/explanation/
 * documents-and-polls.md, "Anonymous ballots"): the vote goes to the
 * server later and without the member's session, and this device counts the
 * box once the poll closed. It goes by what its sender sealed, and takes
 * no vote where the server says otherwise or the sender is not certain:
 * whoever sealed the poll may tell the ballots' voters apart with a server
 * that helps them.
 */
export function AnonymousSealedPoll({
  trusted,
  message,
  sealed,
  question,
  content,
}: {
  /** The message is from a verified device of whom the server names. */
  trusted: boolean;
  message: Message;
  sealed: SealedView;
  question: string;
  content: Content;
}) {
  const { t } = useTranslation();
  const terms = content.anonymous;
  if (!trusted || !agrees(sealed, terms))
    return (
      <Warning
        title={t('encryption.poll.anonymous.mismatchTitle')}
        body={t(`encryption.poll.anonymous.${trusted ? 'mismatch' : 'unverified'}`)}
      />
    );
  return <Agreed {...{ message, sealed, question, content, terms }} />;
}

type AgreedPoll = Omit<Parameters<typeof AnonymousSealedPoll>[0], 'trusted'> & { terms: Terms };

/** The poll and its count, as they stand for the member on this device. */
function useStanding({ message, sealed, content, terms }: AgreedPoll) {
  const passed = usePassed(terms.closesAt);
  const archived = useMyChannels().data?.find((c) => c.id === message.channelId)?.archived === true;
  const mine = useMyVote(message, passed).data;
  // The server closes it within a minute after its time, and says so.
  const counting = useCount(message, passed && sealed.closedAt !== undefined);
  const count = counting.data;
  const choice = mine?.choice;
  const mayChange = terms.votes === 'changeable' && !passed && !archived;
  const poll = useMemo(
    () =>
      pollOf(content, terms, count, {
        choice: choice ?? [],
        canChange: mayChange && (choice?.length ?? 0) > 0,
      }),
    [content, terms, count, choice, mayChange],
  );
  const canVote =
    !passed && (mine?.state === 'unfinished' || (mine?.state === 'none' && sealed.canVote));
  return { passed, mine, poll, canVote, counting };
}

function Agreed(props: AgreedPoll) {
  const { message, sealed, question, terms } = props;
  const { t } = useTranslation();
  const names = useNames();
  const { passed, mine, poll, canVote, counting } = useStanding(props);
  const count = counting.data;
  const pollCode = usePollCode(message, !passed).data ?? undefined;
  const wiring: PollWiring = {
    question,
    closedAt: passed ? (sealed.closedAt ?? terms.closesAt) : undefined,
    canVote,
    vote: useVoteAnonymously(message),
    votes: undefined,
    counted: countLines(t, count, passed),
    code: codeLine(t, count, pollCode),
    // One missing from the box counts in no version: Doubts says so.
    notes:
      count?.state === 'counted' && count.mine === 'missing'
        ? []
        : voteLines(t, mine, sealed, passed),
  };
  return (
    <>
      <PollView message={message} poll={poll} author={names(message.authorId)} wiring={wiring} />
      {count && <Doubts count={count} />}
      <ErrorText error={counting.error} />
    </>
  );
}

/** What makes the count one not to rely on. */
function Doubts({ count }: { count: Count }) {
  const { t } = useTranslation();
  if (count.state === 'split')
    return (
      <Warning
        title={t('encryption.poll.anonymous.splitTitle')}
        body={t('encryption.poll.anonymous.split', { count: count.others })}
      />
    );
  if (count.state === 'stuffed')
    return (
      <Warning
        title={t('encryption.poll.anonymous.stuffedTitle')}
        body={t('encryption.poll.anonymous.stuffed', {
          ballots: count.ballots,
          asked: count.asked,
        })}
      />
    );
  if (count.state !== 'counted') return null;
  return (
    <>
      {count.unproven > 0 && (
        <Warning
          title={t('encryption.poll.anonymous.unprovenTitle')}
          body={t('encryption.poll.anonymous.unproven', { count: count.unproven })}
        />
      )}
      {count.mine === 'missing' && (
        <Warning
          title={t('encryption.poll.anonymous.missingTitle')}
          body={t('encryption.poll.anonymous.missing')}
        />
      )}
    </>
  );
}
