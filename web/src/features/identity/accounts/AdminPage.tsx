// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Loading, Stack } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { useWorkspaceSettings } from '../../workspace';
import { McpSignInForm, RulesForm, WorkspaceForm } from '../../workspace/settings';
import { StatisticsPanel } from '../../workspace/statistics';
import { ErrorText } from '../../../ui/ErrorText';
import { People } from './People';
import { McpClients } from '../mcpclients';
import { ServiceAccounts } from '../serviceaccounts';

// The administration's people, service accounts and workspace sections; the API refuses all of
// it to anyone but admins.

/** /admin/people: the accounts, with inviting people. */
export function PeopleAdminPage() {
  return <People />;
}

/** /admin/service-accounts: the accounts of scripts and integrations. */
export function ServiceAccountsAdminPage() {
  return <ServiceAccounts />;
}

/** /admin/workspace: the workspace's name and logo, its rules, the sign-in
 * of MCP tools with the clients registered in advance, and its
 * statistics. The settings load first, so each starts from the stored
 * values. */
export function WorkspaceAdminPage() {
  const { t } = useTranslation();
  const settings = useWorkspaceSettings();
  return (
    <Stack gap={32}>
      {settings.isPending && <Loading label={t('ui.loading')} />}
      <ErrorText error={settings.error} />
      {settings.data && (
        <>
          <WorkspaceForm settings={settings.data} />
          <RulesForm settings={settings.data} />
          <McpSignInForm settings={settings.data} />
          <McpClients />
        </>
      )}
      <StatisticsPanel />
    </Stack>
  );
}
