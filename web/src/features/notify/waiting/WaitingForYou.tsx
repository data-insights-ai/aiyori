// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Stack } from '@data-insights-ai/ui';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { PartBoundary } from '../../../ui/PartBoundary';
import { ConversationTopics } from '../../../realtime/useTopic';
import { slot } from '../../slots';
import { useProposals } from './queries';
import './waiting.css';

/**
 * Waiting for you, at the top of Activity: everything an agent or a
 * workflow left for the person's yes, oldest first, with how many; each
 * is decided in place by the part of the feature that keeps its kind. A
 * kind no feature shows is left out.
 */
export function WaitingForYou() {
  const { t } = useTranslation();
  const id = useId();
  const proposals = useProposals();
  const parts = new Map(slot('proposals').map((p) => [p.kind, p.Part]));
  const items = (proposals.data ?? []).filter((p) => parts.has(p.kind));
  if (items.length === 0 && !proposals.error) return null;
  return (
    <section aria-labelledby={id} className="waiting">
      <h2 id={id} className="waiting-title">
        {t('inbox.waiting.title')}{' '}
        <span className="waiting-count">{t('inbox.waiting.count', { count: items.length })}</span>
      </h2>
      <ErrorText error={proposals.error} />
      <Stack gap={8}>
        {items.map((p) => {
          const Part = parts.get(p.kind);
          return (
            Part && (
              <PartBoundary key={p.id}>
                <Part proposal={p} />
              </PartBoundary>
            )
          );
        })}
      </Stack>
      {/* One decided by someone else goes, in a large conversation too. */}
      <ConversationTopics ids={items.flatMap((p) => p.channelId ?? [])} />
    </section>
  );
}
