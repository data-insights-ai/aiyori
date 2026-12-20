// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { TextLink } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import { messageLink, usePlaceName } from '../../chat';
import type { Proposal } from '../../notify';
import { useNames } from '../../people/directory';
import { Confirmation } from './ConfirmCall';
import type { AssistantConfirmation } from './hookQueries';

/** A tool call or a question an assistant's answer waits for, in Waiting
 * for you: decided or answered in place, as under the answer, with the
 * way to that answer. */
export function ToolCallItem({ proposal }: { proposal: Proposal }) {
  const { t } = useTranslation();
  const c = proposal.details as unknown as AssistantConfirmation;
  const name = useNames();
  const placeName = usePlaceName();
  const author = name(proposal.proposedBy);
  const place = placeName(c.channelId, proposal.threadRootId);
  return (
    <section aria-label={t('hooks.confirm.waiting', { name: author, place })}>
      <Confirmation confirmation={c} author={author} />
      <TextLink
        render={
          <Link
            {...messageLink({
              id: c.replyId,
              channelId: c.channelId,
              ...(proposal.threadRootId ? { threadRootId: proposal.threadRootId } : {}),
            })}
          />
        }
      >
        {t('hooks.confirm.openAnswer', { place })}
      </TextLink>
    </section>
  );
}
