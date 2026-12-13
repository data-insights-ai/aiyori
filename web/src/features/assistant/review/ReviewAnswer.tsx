// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Toolbar } from '@data-insights-ai/ui';
import { type ReactNode, useId } from 'react';
import { useTranslation } from 'react-i18next';

import { useMe } from '../../identity';
import { ErrorText } from '../../../ui/ErrorText';
import { type AnswerPreview, useAnswerPreview, useDecideAnswerPreview } from './reviewQueries';
import './review.css';
import '../assistant.css';

type Props = {
  answerId: string;
  /** Who the answer is for. */
  forId: string | undefined;
  author: string;
  /** The channel's name, undefined in a direct conversation. */
  channel: string | undefined;
  /** Renders the answer's Markdown as the conversation does. */
  render: (text: string) => ReactNode;
};

/**
 * An answer held for the person who asked (waitingFor review): its run
 * read their own calendar, Drive or mail where others read. They read it,
 * with the sources it names, and post it to the conversation or keep it;
 * everyone else reads that it waits for them.
 */
export function ReviewAnswer({ answerId, forId, author, channel, render }: Props) {
  const { t } = useTranslation();
  const mine = useMe().data?.id === forId;
  const preview = useAnswerPreview(answerId, mine).data;
  if (!mine)
    return <p className="msg-answer-status">{t('assistants.review.waiting', { name: author })}</p>;
  if (!preview) return null;
  return <Review preview={preview} author={author} channel={channel} render={render} />;
}

function Review({
  preview,
  author,
  channel,
  render,
}: { preview: AnswerPreview; author: string } & Pick<Props, 'channel' | 'render'>) {
  const { t } = useTranslation();
  const id = useId();
  const decide = useDecideAnswerPreview(preview);
  return (
    <section className="msg-answer-confirm" aria-labelledby={`${id}-title`}>
      <p id={`${id}-title`}>
        <strong>{t('assistants.review.title')}</strong>
      </p>
      <p>{t('assistants.review.why', { name: author })}</p>
      <div className="answer-preview-text">{render(preview.text)}</div>
      <Toolbar>
        <Button
          size="sm"
          loading={decide.isPending && decide.variables}
          disabled={decide.isPending}
          onClick={() => {
            decide.mutate(true);
          }}
        >
          {channel ? t('assistants.review.post', { channel }) : t('assistants.review.postHere')}
        </Button>
        <Button
          size="sm"
          variant="secondary"
          loading={decide.isPending && !decide.variables}
          disabled={decide.isPending}
          onClick={() => {
            decide.mutate(false);
          }}
        >
          {t('assistants.review.keep')}
        </Button>
      </Toolbar>
      <ErrorText error={decide.error} conflict={t('assistants.review.gone')} />
    </section>
  );
}

/** An answer its person kept: only they can open its text again. */
export function KeptAnswer({ answerId, forId, render }: Omit<Props, 'author' | 'channel'>) {
  const { t } = useTranslation();
  const mine = useMe().data?.id === forId;
  const preview = useAnswerPreview(answerId, mine).data;
  if (!mine || !preview) return null;
  return (
    <details className="answer-preview-kept">
      <summary>{t('assistants.review.show')}</summary>
      <div className="answer-preview-text">{render(preview.text)}</div>
    </details>
  );
}
