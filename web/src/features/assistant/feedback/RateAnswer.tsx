// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button } from '@data-insights-ai/ui';
import { ThumbsDown, ThumbsUp } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { type RatingReason, ratingReasons, useMyRating, useRateAnswer } from './feedbackQueries';
import './feedback.css';

/** Whether a done answer helped: helpful or not, and for one that did
 * not, why. Pressing the pressed choice again takes the rating back. The
 * rating counts for the version of the assistant that answered; its
 * owner sees it in sums, without the rater's name. */
export function RateAnswer({ answerId, author }: { answerId: string; author: string }) {
  const { t } = useTranslation();
  const rating = useMyRating(answerId).data ?? undefined;
  const rate = useRateAnswer(answerId);
  const choose = (helpful: boolean) => {
    rate.mutate(rating?.helpful === helpful ? null : { helpful });
  };
  return (
    <div
      className="answer-rating"
      role="group"
      aria-label={t('assistants.rating.label', { name: author })}
    >
      <Button
        variant="ghost"
        size="sm"
        iconOnly
        aria-pressed={rating?.helpful === true}
        aria-label={t('assistants.rating.helpful')}
        title={t('assistants.rating.helpful')}
        disabled={rate.isPending}
        onClick={() => {
          choose(true);
        }}
      >
        <ThumbsUp aria-hidden />
      </Button>
      <Button
        variant="ghost"
        size="sm"
        iconOnly
        aria-pressed={rating?.helpful === false}
        aria-label={t('assistants.rating.unhelpful')}
        title={t('assistants.rating.unhelpful')}
        disabled={rate.isPending}
        onClick={() => {
          choose(false);
        }}
      >
        <ThumbsDown aria-hidden />
      </Button>
      {rating?.helpful === false && (
        <label className="answer-rating-reason">
          <span className="sr-only">{t('assistants.rating.reason')}</span>
          <select
            value={rating.reason ?? ''}
            disabled={rate.isPending}
            onChange={(event) => {
              const reason = event.target.value as RatingReason | '';
              rate.mutate(reason === '' ? { helpful: false } : { helpful: false, reason });
            }}
          >
            <option value="">{t('assistants.rating.noReason')}</option>
            {ratingReasons.map((r) => (
              <option key={r} value={r}>
                {t(`assistants.rating.reasons.${r}`)}
              </option>
            ))}
          </select>
        </label>
      )}
      <ErrorText error={rate.error} />
    </div>
  );
}
