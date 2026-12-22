// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Checkbox, ChoiceGroup, Fact, FactList, Stack, TextArea } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { WorkspaceChange, WorkspaceSettings } from '..';
import { WorkspaceSettingsSection } from './SettingsForm';

type Mode = WorkspaceSettings['mcpOAuth'];

interface Draft {
  mode: Mode;
  hosts: string;
  ownerReading: boolean;
}

const draftOf = (s: WorkspaceSettings): Draft => ({
  mode: s.mcpOAuth,
  hosts: s.mcpOAuthHosts.join('\n'),
  ownerReading: s.mcpOwnerReading,
});

/** The hosts as typed, one a line or separated by commas; the server
 * checks and orders them. */
const hostsOf = (text: string) =>
  text
    .split(/[\s,]+/)
    .map((h) => h.trim())
    .filter(Boolean);

function changeOf(d: Draft): WorkspaceChange {
  return { mcpOAuth: d.mode, mcpOAuthHosts: hostsOf(d.hosts), mcpOwnerReading: d.ownerReading };
}

/** Whether AI tools may connect over MCP with a sign-in (docs/explanation/mcp-oauth.md): for
 * every tool, only those that return to listed hosts, or none; and
 * whether a connected tool may read for its owner when asked. */
export function McpSignInForm({ settings }: { settings: WorkspaceSettings }) {
  const { t } = useTranslation();
  const [draft, setDraft] = useState(() => draftOf(settings));
  return (
    <WorkspaceSettingsSection
      title={t('workspace.mcp.title')}
      facts={
        <FactList layout="stacked">
          <Fact label={t('workspace.mcp.mode')}>{t(`workspace.mcp.${settings.mcpOAuth}`)}</Fact>
          {settings.mcpOAuth === 'hosts' && (
            <Fact label={t('workspace.mcp.hosts')}>
              {settings.mcpOAuthHosts.join(', ') || t('workspace.mcp.noHosts')}
            </Fact>
          )}
          <Fact label={t('workspace.mcp.ownerReading')}>
            {t(settings.mcpOwnerReading ? 'chat.settings.yes' : 'chat.settings.no')}
          </Fact>
        </FactList>
      }
      onEdit={() => {
        setDraft(draftOf(settings));
      }}
      change={() => changeOf(draft)}
    >
      <Stack variant="form">
        <ChoiceGroup
          name="mcp-oauth"
          legend={t('workspace.mcp.mode')}
          hint={t('workspace.mcp.modeHint')}
          value={draft.mode}
          onChange={(next) => {
            setDraft((d) => ({ ...d, mode: next === 'off' || next === 'hosts' ? next : 'on' }));
          }}
          options={[
            { value: 'on', label: t('workspace.mcp.on') },
            { value: 'hosts', label: t('workspace.mcp.hosts') },
            { value: 'off', label: t('workspace.mcp.off') },
          ]}
        />
        {draft.mode === 'hosts' && (
          <TextArea
            id="mcp-hosts"
            label={t('workspace.mcp.hostList')}
            hint={t('workspace.mcp.hostListHint')}
            value={draft.hosts}
            rows={4}
            onChange={(event) => {
              setDraft((d) => ({ ...d, hosts: event.target.value }));
            }}
          />
        )}
        <Checkbox
          id="mcp-owner-reading"
          label={t('workspace.mcp.ownerReading')}
          description={t('workspace.mcp.ownerReadingHint')}
          checked={draft.ownerReading}
          onChange={(event) => {
            setDraft((d) => ({ ...d, ownerReading: event.target.checked }));
          }}
        />
      </Stack>
    </WorkspaceSettingsSection>
  );
}
