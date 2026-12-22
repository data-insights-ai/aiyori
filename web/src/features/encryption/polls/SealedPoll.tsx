// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { ErrorText } from '../../../ui/ErrorText';
import { type Poll, PollView, type PollWiring } from '../../chat/polls';
import { useMe } from '../../identity';
import { useNames } from '../../people/directory';
import type { Payload } from '../crypto';
import { useCastBallot, useCloseSealedPoll, useTally } from './ballotQueries';
import type { Tally } from './tally';

type Message = components['schemas']['Message'];
type SealedPollView = NonNullable<Message['sealedPoll']>;

/** The longest a browser's timer waits (2^31 - 1 ms, about 24 days). */
const longestTimer = 2_147_483_647;

/** Whether the instant passed by this browser's clock, turning true at
 * it: the server sends no event when a poll's closesAt passes. */
function usePassed(at: string | undefined): boolean {
  const when = at === undefined ? Number.POSITIVE_INFINITY : Date.parse(at);
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!Number.isFinite(when) || now >= when) return;
    const timer = setTimeout(
      () => {
        setNow(Date.now());
      },
      Math.min(when - now, longestTimer),
    );
    return () => {
      clearTimeout(timer);
    };
  }, [when, now]);
  return now >= when;
}

/** The poll as the plain channel's poll shows it, from what the server
 * keeps of it and what this device tallied. */
function pollOf(
  sealed: SealedPollView,
  content: NonNullable<Payload['poll']>,
  counted: Tally | undefined,
  { me, passed }: { me: string | undefined; passed: boolean },
): Poll {
  const mine = counted?.counted.find((c) => c.userId === me)?.choice;
  return {
    options: content.options.map((label, i) => ({
      value: String(i + 1),
      label,
      votes: counted?.votes.get(String(i + 1)) ?? 0,
    })),
    multiple: content.multiple,
    ...(sealed.closesAt === undefined ? {} : { closesAt: sealed.closesAt }),
    votes: sealed.votes,
    ballot: 'open',
    recordsDecision: false,
    voters: counted?.counted.length ?? 0,
    voted: sealed.voted,
    ...(mine ? { myChoice: mine } : {}),
    canChange: sealed.canChange && !passed,
    countsShown: counted !== undefined,
  };
}

/**
 * A sealed poll of an end-to-end encrypted channel (docs/explanation/documents-and-polls.md, "Polls,
 * sealed"), shown as a plain channel's poll: its options from the sealed
 * message, its results tallied on this device from the ballots it opens,
 * a vote sealed here. Ballots this device cannot open, and those it
 * drops, are counted apart. It stops taking a vote at closesAt by this
 * browser's clock.
 */
export function SealedPoll({
  message,
  sealed,
  question,
  content,
}: {
  message: Message;
  sealed: SealedPollView;
  /** The sealed message's text. */
  question: string;
  content: NonNullable<Payload['poll']>;
}) {
  const { t } = useTranslation();
  const me = useMe().data?.id;
  const names = useNames();
  const shape = useMemo(
    () => ({ options: content.options.length, multiple: content.multiple }),
    [content],
  );
  const tally = useTally(message, shape);
  const counted = tally.data;
  const passed = usePassed(sealed.closesAt);
  const poll = useMemo(
    () => pollOf(sealed, content, counted, { me, passed }),
    [sealed, content, counted, me, passed],
  );
  const vote = useCastBallot(message);
  const close = useCloseSealedPoll(message);
  const wiring: PollWiring = {
    question,
    closedAt: sealed.closedAt ?? (passed ? sealed.closesAt : undefined),
    canVote: sealed.canVote && !passed,
    vote,
    close,
    votes: counted?.counted.map((c) => ({
      userId: c.userId,
      values: { choice: { selected: c.choice } },
    })),
    notes: [
      ...(counted?.unopened ? [t('encryption.poll.unopened', { count: counted.unopened })] : []),
      ...(counted?.dropped ? [t('encryption.poll.dropped', { count: counted.dropped })] : []),
    ],
  };
  return (
    <>
      <PollView message={message} poll={poll} author={names(message.authorId)} wiring={wiring} />
      {/* The ballots could not be listed or this device could not follow
          the group: said as such, with Try again, not as ballots it
          cannot open. */}
      <ErrorText error={tally.error} />
    </>
  );
}
