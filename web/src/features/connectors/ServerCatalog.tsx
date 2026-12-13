// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Fact,
  FactList,
  RecordDetail,
  RecordStatus,
  Select,
  Stack,
  StatusPill,
  Switch,
  TextField,
} from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { entryOf } from '../../i18n/i18n';
import { ErrorText } from '../../ui/ErrorText';
import { slot } from '../slots';
import { Collection, RecordRow, useCreating, useOpened } from '../../ui/lists/collection';
import { RemovePanel, FormDialog, SideDialog } from '../../ui/page/dialogs';
import {
  type ConnectorServer,
  type ConnectorServerRequest,
  useConnectorServers,
  useCreateConnectorServer,
  useDeleteConnectorServer,
  useUpdateConnectorServer,
} from './connectorQueries';

/** The admins' catalog of remote MCP servers and outside A2A agents: only
 * a server listed here can be bound to anything. "Add server" lists
 * another; each row opens its server. */
export function ServerCatalog() {
  const { t } = useTranslation();
  const servers = useConnectorServers();
  const creating = useCreating();
  const opened = useOpened<string>();
  const open = servers.data?.find((s) => s.id === opened.opened);
  return (
    <Stack gap={16}>
      <Collection
        error={<ErrorText error={servers.error} />}
        title={t('connectors.catalog')}
        note={t('connectors.catalogIntro')}
        newLabel={t('connectors.addServer')}
        onNew={creating.start}
        pending={servers.isPending}
        empty={
          servers.data?.length === 0 && {
            title: t('connectors.noServers'),
            body: t('connectors.noServersBody'),
          }
        }
      >
        {servers.data?.map((s) => (
          <RecordRow
            key={s.id}
            title={s.title}
            onOpen={() => {
              opened.open(s.id);
            }}
          >
            <RecordDetail>{[s.name, s.url].filter(Boolean).join(' · ')}</RecordDetail>
            <RecordStatus>
              {s.kind !== 'mcp' && (
                <StatusPill tone="neutral">{t(entryOf(kindLabel, s.kind) ?? s.kind)}</StatusPill>
              )}
              <StatusPill tone="neutral">{t(entryOf(authLabel, s.auth) ?? s.auth)}</StatusPill>
              {s.kind === 'builtin' && (
                <StatusPill tone={s.enabled ? 'ok' : 'neutral'}>
                  {t(s.enabled ? 'connectors.on' : 'connectors.off')}
                </StatusPill>
              )}
            </RecordStatus>
          </RecordRow>
        ))}
      </Collection>
      {open && <ServerDialog server={open} onClose={opened.close} />}
      {creating.opened && <AddServer onClose={creating.close} />}
    </Stack>
  );
}

/** One server of the catalog, opened from its row. */
function ServerDialog({ server, onClose }: { server: ConnectorServer; onClose: () => void }) {
  const { t } = useTranslation();
  const remove = useDeleteConnectorServer(server.id);
  const update = useUpdateConnectorServer(server.id);
  return (
    <SideDialog
      eyebrow={t('connectors.serverEyebrow')}
      title={server.title}
      {...(server.description ? { lede: server.description } : {})}
      onClose={onClose}
    >
      <Stack gap={24}>
        <FactList layout="stacked">
          <Fact label={t('connectors.name')} mono>
            {server.name}
          </Fact>
          {server.url && (
            <Fact label={t('connectors.url')} mono>
              {server.url}
            </Fact>
          )}
          <Fact label={t('connectors.protocol')}>
            {t(entryOf(kindLabel, server.kind) ?? server.kind)}
          </Fact>
          <Fact label={t('connectors.auth')}>
            {t(entryOf(authLabel, server.auth) ?? server.auth)}
          </Fact>
        </FactList>
        {server.kind === 'builtin' ? (
          <>
            <Enabled server={server} update={update} />
            <OwnAppsSwitch server={server} update={update} />
          </>
        ) : (
          server.auth === 'oauth' && <ChannelsUseOrganization server={server} update={update} />
        )}
        <ErrorText error={update.error} />
        {/* A built-in connector comes with Aiyori: it is turned off, never removed. */}
        {server.kind !== 'builtin' && (
          <RemovePanel
            title={t('connectors.deleteServer', { name: server.title })}
            body={t('connectors.deleteServerBody')}
            remove={remove}
            onRemoved={onClose}
          >
            <ErrorText error={remove.error} />
          </RemovePanel>
        )}
      </Stack>
    </SideDialog>
  );
}

/** Whether channels without a sign-in of their own use the organization's:
 * whoever owns a channel adds servers to it, so only an admin opens the
 * organization's account to them. It applies at once, so it is a switch. */
function ChannelsUseOrganization({
  server,
  update,
}: {
  server: ConnectorServer;
  update: ReturnType<typeof useUpdateConnectorServer>;
}) {
  const { t } = useTranslation();
  const id = useId();
  return (
    <Switch
      id={`${id}-channels`}
      on={server.channelsUseOrganization}
      onToggle={(on) => {
        update.mutate({ channelsUseOrganization: on });
      }}
      title={t('connectors.channelsUseOrganization')}
      description={
        server.channelsUseOrganization
          ? t('connectors.channelsUseOrganizationOn')
          : t('connectors.channelsUseOrganizationOff')
      }
      layout="row"
      disabled={update.isPending}
    />
  );
}

/** Whether the organization's people may connect a built-in connector
 * (Google) and their runs use it. Turning it off keeps their connections,
 * unused until it is on again. */
function Enabled({
  server,
  update,
}: {
  server: ConnectorServer;
  update: ReturnType<typeof useUpdateConnectorServer>;
}) {
  const { t } = useTranslation();
  const id = useId();
  return (
    <Switch
      id={`${id}-enabled`}
      on={server.enabled}
      onToggle={(on) => {
        update.mutate({ enabled: on });
      }}
      title={t('connectors.enabled', { name: server.title })}
      description={t(server.enabled ? 'connectors.enabledOn' : 'connectors.enabledOff')}
      layout="row"
      disabled={update.isPending}
    />
  );
}

/** Whether people may connect a built-in connector's accounts with
 * apps of their own (its panel's own words, `ownApps.allowedOn`): for accounts the organization's app does not
 * serve. Off, the accounts connected with one stay, unused. */
function OwnAppsSwitch({
  server,
  update,
}: {
  server: ConnectorServer;
  update: ReturnType<typeof useUpdateConnectorServer>;
}) {
  const { t } = useTranslation();
  const id = useId();
  const provider = slot('builtinConnectors').find((p) => p.connector === server.name)?.ownApps;
  return (
    <Switch
      id={`${id}-own-apps`}
      on={server.ownApps}
      onToggle={(on) => {
        update.mutate({ ownApps: on });
      }}
      title={t('connectors.ownApps.allowed', { connector: server.title })}
      description={t(
        server.ownApps
          ? (provider?.allowedOn ?? 'connectors.ownApps.allowedOn')
          : 'connectors.ownApps.allowedOff',
        { connector: server.title },
      )}
      layout="row"
      disabled={update.isPending}
    />
  );
}

/** The label of each way to sign in. */
const authLabel = {
  oauth: 'connectors.signsIn',
  token: 'connectors.takesToken',
  none: 'connectors.open',
} as const;

const kindLabel = {
  mcp: 'connectors.protocolMcp',
  a2a: 'connectors.protocolA2a',
  builtin: 'connectors.protocolBuiltin',
} as const;

const empty: ConnectorServerRequest = {
  name: '',
  title: '',
  url: '',
  kind: 'mcp',
  auth: 'oauth',
};

function AddServer({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation();
  const id = useId();
  const create = useCreateConnectorServer();
  const [server, setServer] = useState(empty);
  const field = (key: 'name' | 'title' | 'url' | 'clientId' | 'description') => ({
    id: `${id}-${key}`,
    value: server[key] ?? '',
    onChange: (event: React.ChangeEvent<HTMLInputElement>) => {
      setServer({ ...server, [key]: event.target.value });
    },
  });
  return (
    <FormDialog
      eyebrow={t('connectors.serverEyebrow')}
      title={t('connectors.addServer')}
      submitLabel={t('connectors.addServer')}
      pending={create.isPending}
      onClose={onClose}
      onSubmit={() => {
        const { clientId, description, ...rest } = server;
        create.mutate(
          { ...rest, ...(clientId ? { clientId } : {}), ...(description ? { description } : {}) },
          { onSuccess: onClose },
        );
      }}
    >
      <TextField {...field('title')} label={t('connectors.title')} required maxLength={100} />
      <TextField
        {...field('name')}
        label={t('connectors.name')}
        hint={t('connectors.nameHint')}
        required
        pattern="[a-z0-9]+(-[a-z0-9]+)*"
        maxLength={32}
      />
      <KindSelects id={id} server={server} onChange={setServer} />
      <TextField
        {...field('url')}
        label={t('connectors.url')}
        hint={t('connectors.urlHint')}
        type="url"
        required
      />
      {server.auth === 'oauth' && (
        <TextField
          {...field('clientId')}
          label={t('connectors.clientId')}
          hint={t('connectors.clientIdHint')}
        />
      )}
      <TextField {...field('description')} label={t('connectors.description')} />
      <ErrorText error={create.error} conflict={t('connectors.nameTaken')} />
    </FormDialog>
  );
}

/** What a new entry is, an MCP server or an outside agent, and how Aiyori
 * signs in to it; an agent takes a credential or none. */
function KindSelects({
  id,
  server,
  onChange,
}: {
  id: string;
  server: ConnectorServerRequest;
  onChange: (server: ConnectorServerRequest) => void;
}) {
  const { t } = useTranslation();
  return (
    <>
      <Select
        id={`${id}-protocol`}
        label={t('connectors.protocol')}
        value={server.kind ?? 'mcp'}
        onChange={(event) => {
          const kind = event.target.value === 'a2a' ? 'a2a' : 'mcp';
          onChange({ ...server, kind, auth: kind === 'a2a' ? 'token' : 'oauth' });
        }}
      >
        <option value="mcp">{t('connectors.protocolMcp')}</option>
        <option value="a2a">{t('connectors.protocolA2a')}</option>
      </Select>
      <Select
        id={`${id}-auth`}
        label={t('connectors.auth')}
        value={server.auth}
        onChange={(event) => {
          onChange({ ...server, auth: authOf(event.target.value) });
        }}
      >
        {server.kind !== 'a2a' && <option value="oauth">{t('connectors.signsIn')}</option>}
        <option value="token">{t('connectors.takesToken')}</option>
        <option value="none">{t('connectors.open')}</option>
      </Select>
    </>
  );
}

function authOf(value: string): ConnectorServerRequest['auth'] {
  return value === 'none' || value === 'token' ? value : 'oauth';
}
