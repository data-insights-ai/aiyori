// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { TextLink } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import { regional } from '../../../i18n/regional';
import { useClock } from '../../people/preferences';
import type { Message } from '..';
import { useTimeZone } from '../../people';
import { zoned } from '../../../ui/when';
import { useNames } from '../../people/directory';

type Quote = NonNullable<Message['quote']>;

/** Above a quote: whose words and when, and the link to the original,
 * which opens it for whoever may read it; none once retention removed it. The words themselves are in the
 * message's text, so readers who may not read the original still see
 * them. */
export function QuoteSource({ quote }: { quote: Quote }) {
  const { t, i18n } = useTranslation();
  const name = useNames()(quote.authorId);
  const clock = useClock();
  const zone = zoned(useTimeZone());
  const time = new Date(quote.createdAt).toLocaleString(regional(i18n.language), {
    dateStyle: 'medium',
    timeStyle: 'short',
    ...zone,
    ...clock,
  });
  return (
    <p className="msg-context msg-quote-source">
      {t('chat.quote.from', { name, time })}
      {quote.messageId && (
        <>
          {' '}
          <TextLink
            quiet
            render={<Link to="/messages/$messageId" params={{ messageId: quote.messageId }} />}
          >
            {t('chat.quote.open')}
          </TextLink>
        </>
      )}
    </p>
  );
}
