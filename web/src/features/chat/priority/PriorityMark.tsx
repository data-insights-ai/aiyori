// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { StatusPill } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import type { MessagePriority } from './priority';

/** "Important" or "Urgent" beside a message's author, as Mattermost
 * labels it; nothing for a standard one. */
export function PriorityMark({ priority }: { priority: MessagePriority | undefined }) {
  const { t } = useTranslation();
  if (!priority || priority.level === 'standard') return null;
  return (
    <StatusPill tone={priority.level === 'urgent' ? 'danger' : 'warn'}>
      {t(`chat.priority.${priority.level}`)}
    </StatusPill>
  );
}
