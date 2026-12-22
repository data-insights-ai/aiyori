// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  RecordActions,
  RecordBadge,
  RecordBody,
  RecordCard,
  RecordDetail,
  StatusPill,
} from '@data-insights-ai/ui';
import { type TFunction } from 'i18next';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { regional } from '../../i18n/regional';
import { useTimeZone } from '../people';
import { Collection } from '../../ui/lists/collection';
import { zoned } from '../../ui/when';

import { ConnectorError } from './ConnectorError';
import {
  type ConnectionSide,
  type ConnectorConnection,
  type ConnectorServer,
  useConnections,
  useConnectorServers,
  useDisconnect,
  useStartConnectorSignIn,
} from './connectorQueries';
import { TokenDialog } from './TokenDialog';

/** A side's sign-ins at the catalog's servers that need one: whose
 * credentials the runs of that side use. Connecting leaves for the
 * server's authorization server, or, for a server that takes a
 * credential, enters it in a dialog. */
export function ConnectionPanel({
  title,
  intro,
  side,
  ownerId,
}: {
  title: string;
  intro: string;
  side: ConnectionSide;
  ownerId?: string;
}) {
  const { t } = useTranslation();
  // A built-in connector (Google) has a panel of its own: a person may
  // connect several accounts there.
  const servers = (useConnectorServers().data ?? []).filter(
    (s) => s.auth !== 'none' && s.kind !== 'builtin',
  );
  const list = useConnections(side, ownerId);
  return (
    <Collection
      title={title}
      note={intro}
      pending={list.isPending}
      error={<ConnectorError error={list.error} />}
      empty={
        list.data !== undefined &&
        servers.length === 0 && {
          title: t('connectors.noServers'),
          body: t('connectors.noServersBody'),
        }
      }
    >
      {list.data &&
        servers.map((s) => (
          <ConnectionRecord
            key={s.id}
            server={s}
            side={side}
            ownerId={ownerId}
            connection={list.data.find((x) => x.serverId === s.id)}
          />
        ))}
    </Collection>
  );
}

function ConnectionRecord({
  server,
  side,
  ownerId,
  connection,
}: {
  server: ConnectorServer;
  side: ConnectionSide;
  ownerId: string | undefined;
  connection: ConnectorConnection | undefined;
}) {
  const { t, i18n } = useTranslation();
  const zone = useTimeZone();
  const signIn = useStartConnectorSignIn();
  const [entering, setEntering] = useState(false);
  const disconnect = useDisconnect(connection?.id ?? '');
  const action = actionOf(server, connection);
  const since = connection
    ? new Date(connection.connectedAt).toLocaleDateString(regional(i18n.language), zoned(zone))
    : undefined;
  return (
    <RecordCard layout="row" title={server.title} heading={3}>
      <RecordDetail>{connectionText(connection, server, since, t)}</RecordDetail>
      {/* Beside the name, so the states line up whatever the actions. */}
      <RecordBadge>
        <ConnectionState connected={connection !== undefined} />
      </RecordBadge>
      <RecordActions>
        <Button
          variant={connection ? 'secondary' : 'primary'}
          aria-label={t(`connectors.${action}`, { name: server.title })}
          size="sm"
          loading={signIn.isPending}
          onClick={() => {
            if (server.auth === 'token') {
              setEntering(true);
              return;
            }
            signIn.mutate({
              serverId: server.id,
              side,
              ...(ownerId && side === 'channel' ? { ownerId } : {}),
            });
          }}
        >
          {t(`connectors.short.${action}`)}
        </Button>
        {connection && (
          <Button
            variant="danger"
            aria-label={t('connectors.disconnect', { name: server.title })}
            size="sm"
            disabled={disconnect.isPending}
            onClick={() => {
              disconnect.mutate();
            }}
          >
            {t('connectors.short.disconnect')}
          </Button>
        )}
      </RecordActions>
      <RecordBody>
        <ConnectorError error={signIn.error ?? disconnect.error} />
        {entering && (
          <TokenDialog
            server={server}
            side={side}
            ownerId={ownerId}
            onClose={() => {
              setEntering(false);
            }}
          />
        )}
      </RecordBody>
    </RecordCard>
  );
}

function ConnectionState({ connected }: { connected: boolean }) {
  const { t } = useTranslation();
  return connected ? (
    <StatusPill tone="ok">{t('connectors.connected')}</StatusPill>
  ) : (
    <StatusPill tone="neutral">{t('connectors.notConnected')}</StatusPill>
  );
}

/** What a record says of its connection: where it signed in, or since
 * when its credential serves, else the server's address. */
function connectionText(
  connection: ConnectorConnection | undefined,
  server: ConnectorServer,
  since: string | undefined,
  t: TFunction,
) {
  if (!connection)
    return `${t(server.auth === 'token' ? 'connectors.kind.token' : 'connectors.kind.signIn')} · ${server.url}`;
  return server.auth === 'token'
    ? t('connectors.connectedWithToken', { since })
    : t('connectors.connectedAt', { issuer: connection.issuer, since });
}

/** The row's action: its visible label is one short word, its accessible
 * name says which server and how (connectors.short and connectors.*). */
function actionOf(server: ConnectorServer, connection: ConnectorConnection | undefined) {
  if (server.auth === 'token') return connection ? 'replaceToken' : 'enterToken';
  return connection ? 'reconnect' : 'connect';
}
