// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { CodeBlock, Stack } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import type { ReachedStep } from './progress';

/** The call of a step that waits for a yes, as it goes out, and the way
 * to the message whose buttons decide: that one names no value where not
 * everyone may read them. The server sends it only to who may. */
export function RunCall({ call }: { call: NonNullable<ReachedStep['call']> }) {
  const { t } = useTranslation();
  return (
    <Stack gap={8}>
      <p>{t('workflows.runCall.asks', { tool: call.tool })}</p>
      <CodeBlock label={t('workflows.runCall.input')}>{call.input}</CodeBlock>
      {call.recipients.length > 0 && (
        <p>{t('workflows.runCall.reaches', { recipients: call.recipients.join(', ') })}</p>
      )}
      {call.messageId && (
        <p>
          <Link to="/messages/$messageId" params={{ messageId: call.messageId }}>
            {t('workflows.runCall.decide')}
          </Link>
        </p>
      )}
    </Stack>
  );
}
