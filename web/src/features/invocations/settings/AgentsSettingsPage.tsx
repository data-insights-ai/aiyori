// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Stack } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { AgentLists } from '../AgentLists';

/**
 * Settings → Agents (ADR 0040): every agent the person owns or may ask,
 * one page for every runtime. Assistants run in Aiyori; service accounts
 * are the person's outside tools, each with its keys, webhook, envelope
 * opt-in and log in its dialog. API keys stay in their own section.
 */
export function AgentsSettingsPage() {
  const { t } = useTranslation();
  return (
    <Stack gap={32}>
      <p className="hint">{t('invocations.settings.intro')}</p>
      <AgentLists place="settings" />
    </Stack>
  );
}
