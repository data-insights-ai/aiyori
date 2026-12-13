// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button } from '@data-insights-ai/ui';
import { X } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import type { Message } from '..';
import { useNames } from '../../people/directory';

/** Above the composer, the message the next one quotes: whose words, the
 * start of them, and the button that drops the quote. */
export function QuoteDraft({ message, onDrop }: { message: Message; onDrop: () => void }) {
  const { t } = useTranslation();
  const name = useNames()(message.authorId);
  const start = message.markdown.split('\n')[0] ?? '';
  return (
    <div className="composer-quote" role="group" aria-label={t('chat.quote.quoting', { name })}>
      <p className="composer-quote-text">
        <span className="composer-quote-who">{t('chat.quote.quoting', { name })}</span>{' '}
        <bdi>{start}</bdi>
      </p>
      <Button
        type="button"
        variant="ghost"
        size="sm"
        iconOnly
        aria-label={t('chat.quote.drop')}
        title={t('chat.quote.drop')}
        onClick={onDrop}
      >
        <X aria-hidden />
      </Button>
    </div>
  );
}
