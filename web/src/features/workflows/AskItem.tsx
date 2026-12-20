// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Notice,
  NoticeAction,
  NoticeIcon,
  NoticeText,
  NoticeTitle,
  TextLink,
} from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { Workflow } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { messageLink, usePlaceName } from '../chat';
import type { Proposal } from '../notify';
import { useNames } from '../people/directory';

/** A workflow's question that waits for the person's answer, in Waiting
 * for you: it is answered with the buttons of its message, so the item
 * leads there. */
export function AskItem({ proposal }: { proposal: Proposal }) {
  const { t } = useTranslation();
  const name = useNames();
  const placeName = usePlaceName();
  const title = t('workflows.asks.title', {
    name: name(proposal.proposedBy),
    place: placeName(proposal.channelId ?? '', proposal.threadRootId),
  });
  return (
    <section aria-label={title}>
      <Notice tone="neutral">
        <NoticeIcon>
          <Workflow />
        </NoticeIcon>
        <NoticeText>
          <NoticeTitle>{title}</NoticeTitle>
        </NoticeText>
        {proposal.channelId && proposal.messageId && (
          <NoticeAction>
            <TextLink
              render={
                <Link
                  {...messageLink({
                    id: proposal.messageId,
                    channelId: proposal.channelId,
                    ...(proposal.threadRootId ? { threadRootId: proposal.threadRootId } : {}),
                  })}
                />
              }
            >
              {t('workflows.asks.answer')}
            </TextLink>
          </NoticeAction>
        )}
      </Notice>
    </section>
  );
}
