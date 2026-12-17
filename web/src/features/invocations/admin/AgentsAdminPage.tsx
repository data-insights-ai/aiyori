// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Fact, FactList, Panel, Stack, Switch } from '@data-insights-ai/ui';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { AgentLists } from '../AgentLists';
import { InvocationLog } from '../InvocationLog';
import { useAgentSettings, useInvocationLog, useSetAgentSettings } from '../queries';

/**
 * Administration → Agents (ADR 0040): the workspace's switch for mention
 * without membership, off by default, whose off ends every outside
 * agent's open calls at once; the caps; every agent, the organization's
 * and people's assistants and service accounts; and every agent's
 * invocations, by ids.
 */
export function AgentsAdminPage() {
  const { t } = useTranslation();
  const id = useId();
  const settings = useAgentSettings();
  const change = useSetAgentSettings();
  const log = useInvocationLog();
  return (
    <Stack gap={24}>
      <p className="hint">{t('invocations.admin.intro')}</p>
      <Panel title={t('invocations.admin.switchTitle')} heading={3}>
        <Switch
          id={`${id}-workspace`}
          on={settings.data?.mentionWithoutMembership ?? false}
          onToggle={(on) => {
            change.mutate(on);
          }}
          title={t('invocations.admin.switch')}
          description={t('invocations.admin.switchHint')}
          layout="row"
          disabled={!settings.data || change.isPending}
        />
        <ErrorText error={settings.error ?? change.error} />
      </Panel>
      {settings.data && (
        <Panel title={t('invocations.admin.capsTitle')} heading={3}>
          <p className="hint">{t('invocations.admin.capsHint')}</p>
          <FactList>
            <Fact label={t('invocations.admin.perAsker')}>
              {t('invocations.admin.perHour', {
                count: settings.data.invocationsPerAskerPerHour,
              })}
            </Fact>
            <Fact label={t('invocations.admin.perChannel')}>
              {t('invocations.admin.perHour', {
                count: settings.data.invocationsPerChannelPerHour,
              })}
            </Fact>
          </FactList>
        </Panel>
      )}
      <AgentLists place="admin" />
      <Panel title={t('invocations.admin.logTitle')} heading={3}>
        <InvocationLog label={t('invocations.log.label')} log={log} showAgent />
      </Panel>
    </Stack>
  );
}
