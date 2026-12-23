// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  DataTable,
  Fact,
  FactList,
  Panel,
  Stack,
  TableBody,
  TableCell,
  TableColumn,
  TableHead,
  TableRow,
  TextLink,
} from '@data-insights-ai/ui';
import { useQuery } from '@tanstack/react-query';
import { Link } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import { regional } from '../../../i18n/regional';
import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import { ErrorText } from '../../../ui/ErrorText';
import { useChannelLookup } from '../../chat/channels';
import { workflowKeys } from '../queries';
import { useWorkflowPolicy } from './queries';

/** The workspace's limits on a workflow's runs, as they apply, with the
 * workflows that started the most runs in the last hour; a part of the
 * Limits page. Admins change the limits in the workflows' policy. */
export function RunLimits() {
  const { t, i18n } = useTranslation();
  const count = new Intl.NumberFormat(regional(i18n.language));
  const channel = useChannelLookup();
  const policy = useWorkflowPolicy();
  const use = useQuery({
    queryKey: workflowKeys.runUse,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/workflow-run-use');
      if (error) fail(error, response);
      return data;
    },
  });
  const limits = policy.data && {
    perHour: Math.min(policy.data.limits.runsPerHour, policy.data.ceilings.runsPerHour),
    atOnce: Math.min(policy.data.limits.runsAtOnce, policy.data.ceilings.runsAtOnce),
  };
  return (
    <Panel title={t('limits.workflows.title')} heading={3}>
      <Stack gap={16}>
        <p className="hint">
          {t('limits.workflows.intro')}{' '}
          <TextLink render={<Link to="/admin/workflows" />}>
            {t('limits.workflows.policy')}
          </TextLink>
        </p>
        <ErrorText error={policy.error ?? use.error} />
        {limits && (
          <FactList>
            <Fact label={t('limits.workflows.perHour')}>
              {t('limits.perHour', { count: limits.perHour })}
            </Fact>
            <Fact label={t('limits.workflows.atOnce')}>{count.format(limits.atOnce)}</Fact>
          </FactList>
        )}
        {limits && use.data?.workflows.length === 0 && (
          <p className="hint">{t('limits.noneThisHour')}</p>
        )}
        {limits && use.data && use.data.workflows.length > 0 && (
          <DataTable narrow="stack" caption={t('limits.workflows.busiest')}>
            <TableHead>
              <TableColumn>{t('limits.workflows.workflow')}</TableColumn>
              <TableColumn>{t('limits.conversation')}</TableColumn>
              <TableColumn align="end">{t('limits.workflows.lastHour')}</TableColumn>
              <TableColumn align="end">{t('limits.workflows.open')}</TableColumn>
            </TableHead>
            <TableBody>
              {use.data.workflows.map((w) => {
                const name = channel(w.channelId)?.name;
                return (
                  <TableRow key={`${w.workflowId} ${w.channelId}`}>
                    <TableCell>{w.name}</TableCell>
                    <TableCell label={t('limits.conversation')}>
                      {name ? `#${name}` : t('limits.otherConversation')}
                    </TableCell>
                    <TableCell align="end" mono label={t('limits.workflows.lastHour')}>
                      {t('ui.use.ofLimit', {
                        used: count.format(w.runsLastHour),
                        limit: count.format(limits.perHour),
                      })}
                    </TableCell>
                    <TableCell align="end" mono label={t('limits.workflows.open')}>
                      {t('ui.use.ofLimit', {
                        used: count.format(w.runsOpen),
                        limit: count.format(limits.atOnce),
                      })}
                    </TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </DataTable>
        )}
      </Stack>
    </Panel>
  );
}
