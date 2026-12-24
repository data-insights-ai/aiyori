// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { CopyValue, Fact, FactList, Panel, Stack, TextField } from '@data-insights-ai/ui';
import { type ReactNode, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ConfirmedRemoval } from '../../../ui/page/dialogs';
import { SettingsSection } from '../../../ui/page/settings';
import { ErrorText } from '../../../ui/ErrorText';
import type { ConnectorServer } from '../connectorQueries';
import {
  type InstallationApp,
  useInstallationApp,
  useRemoveInstallationApp,
  useSetInstallationApp,
} from './installationAppQueries';

/**
 * The installation's OAuth client of a built-in connector (`connector`, its
 * catalog name), for its page of the administration (Google Workspace):
 * the redirect URI to register at the provider, the client ID, the client
 * changed with its secret, which is never shown again, and removing it,
 * whose consequences `removeBody` says. `lead` opens the panel;
 * `children` follow it while the client is set up (what it brings).
 */
export function InstallationApp({
  connector,
  lead,
  removeBody,
  children,
}: {
  connector: string;
  lead: ReactNode;
  removeBody: string;
  children: ReactNode;
}) {
  const { t } = useTranslation();
  const { server, app, error } = useInstallationApp(connector);
  return (
    <Stack gap={32}>
      <Panel title={t('connectors.installationApp.title')} heading={2}>
        <Stack gap={24}>
          <div>{lead}</div>
          <ErrorText error={error} />
          {server?.redirectUri && <Redirect uri={server.redirectUri} />}
          {server && app !== undefined && <ClientForm server={server} app={app} />}
        </Stack>
      </Panel>
      {server && app && (
        <>
          {children}
          <RemoveClient server={server} body={removeBody} />
        </>
      )}
    </Stack>
  );
}

/** The redirect URI the client registers at Google. */
function Redirect({ uri }: { uri: string }) {
  const { t } = useTranslation();
  return (
    <FactList layout="stacked">
      <Fact label={t('connectors.installationApp.redirect')}>
        <CopyValue
          value={uri}
          copyLabel={t('connectors.installationApp.copyRedirect')}
          copiedLabel={t('connectors.installationApp.copied')}
          failedLabel={t('ui.copyFailed')}
          mono
        />
      </Fact>
    </FactList>
  );
}

/** The client ID, changed together with the secret. */
function ClientForm({ server, app }: { server: ConnectorServer; app: InstallationApp | null }) {
  const { t } = useTranslation();
  const id = useId();
  const save = useSetInstallationApp(server.id);
  const [clientId, setClientId] = useState(app?.clientId ?? '');
  const [clientSecret, setClientSecret] = useState('');
  return (
    <SettingsSection
      title={t('connectors.installationApp.client')}
      editLabel={t(app ? 'connectors.installationApp.change' : 'connectors.installationApp.setUp')}
      saveLabel={t('connectors.installationApp.save')}
      facts={
        <FactList layout="stacked">
          <Fact label={t('connectors.installationApp.clientId')} mono={Boolean(app)}>
            {app?.clientId ?? t('connectors.installationApp.notSet')}
          </Fact>
        </FactList>
      }
      onEdit={() => {
        setClientId(app?.clientId ?? '');
        setClientSecret('');
        save.reset();
      }}
      onSave={(done) => {
        save.mutate(
          { clientId: clientId.trim(), clientSecret: clientSecret.trim() },
          { onSuccess: done },
        );
      }}
      saving={save.isPending}
    >
      <p className="hint">{t('connectors.installationApp.secretHint')}</p>
      <TextField
        id={`${id}-client`}
        label={t('connectors.installationApp.clientId')}
        value={clientId}
        maxLength={255}
        autoComplete="off"
        required
        onChange={(event) => {
          setClientId(event.target.value);
        }}
      />
      <TextField
        id={`${id}-secret`}
        type="password"
        label={t('connectors.installationApp.clientSecret')}
        value={clientSecret}
        maxLength={255}
        autoComplete="off"
        required
        onChange={(event) => {
          setClientSecret(event.target.value);
        }}
      />
      <ErrorText error={save.error} invalid={t('connectors.installationApp.invalid')} />
    </SettingsSection>
  );
}

/** Removing the client, which disconnects the accounts connected with it
 * (`body`, as the connector's page says it). */
function RemoveClient({ server, body }: { server: ConnectorServer; body: string }) {
  const { t } = useTranslation();
  const remove = useRemoveInstallationApp(server.id);
  return (
    <ConfirmedRemoval
      title={t('connectors.installationApp.remove')}
      body={body}
      confirmLabel={t('connectors.installationApp.removeConfirm')}
      pending={remove.isPending}
      error={<ErrorText error={remove.error} />}
      remove={(close) => {
        remove.mutate(undefined, { onSettled: close });
      }}
    />
  );
}
