// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// What the assistants add to an answer in a conversation (slot
// answerParts), each shown only for the answers it concerns.
import { useChannel } from '../chat';
import type { AnswerPartProps } from '../slots';
import { ConfirmCall } from './aihooks';
import { RateAnswer } from './feedback';
import { KeptAnswer, ReviewAnswer } from './review';

/** The asker's review of an answer held for them (waiting for review). */
export function AnswerReview(props: AnswerPartProps) {
  const { answer } = props;
  if (answer.state !== 'waiting' || answer.waitingFor !== 'review') return null;
  return <Review {...props} />;
}

function Review({ id, channelId, answer, author, render }: AnswerPartProps) {
  const channel = useChannel(channelId).data;
  return (
    <ReviewAnswer
      answerId={id}
      forId={answer.forId}
      author={author}
      channel={channel?.kind === 'direct' ? undefined : channel?.name}
      render={render}
    />
  );
}

/** The call an answer waits for the reader to confirm, or the question it
 * asks them; not a review. Chat shows no answer part while one waits for
 * a sandbox. */
export function AnswerConfirmation({ id, answer, author }: AnswerPartProps) {
  if (answer.state !== 'waiting' || answer.waitingFor === 'review') return null;
  return <ConfirmCall replyId={id} author={author} />;
}

/** Whether a done answer helped; a kept one is not the conversation's. */
export function AnswerRating({ id, answer, author }: AnswerPartProps) {
  if (answer.state !== 'done' || answer.problem === 'keptPrivate') return null;
  return <RateAnswer answerId={id} author={author} />;
}

/** The text of an answer its person kept, for them alone. */
export function AnswerKept({ id, answer, render }: AnswerPartProps) {
  if (answer.problem !== 'keptPrivate') return null;
  return <KeptAnswer answerId={id} forId={answer.forId} render={render} />;
}
