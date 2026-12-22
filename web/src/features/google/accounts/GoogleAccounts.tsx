// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  RecordActions,
  RecordBody,
  RecordCard,
  RecordDetail,
  Stack,
  Switch,
} from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { regional } from '../../../i18n/regional';
import { Collection } from '../../../ui/lists/collection';
import { zoned } from '../../../ui/when';
import { useTimeZone } from '../../people';
import {
  type ConnectorConnection,
  ConnectorError,
  type ConnectorServer,
  useDisconnect,
  useUpdateConnection,
} from '../../connectors';
import { AddGoogleAccount } from './AddGoogleAccount';
import { useConnectGoogle, useGoogle } from '../googleQueries';

/** Where a sign-in started here comes back to. */
const here = '/settings/connectors';

/**
 * Settings → Connectors, Google: the person's Google accounts, one or
 * more, each with what Aiyori may use of it. A switch turns an access the
 * account granted off or on again; one it did not grant is asked of
 * Google for that account. /meet creates calls in the first account; an
 * assistant reads the account the person names, else the first that
 * grants what it reads. The connectors page shows it, for the catalog's
 * Google (`server`, undefined while the catalog loads or failed), with
 * the person's own Google apps below.
 */
export function GoogleAccounts({ server }: { server: ConnectorServer | undefined }) {
  const { t } = useTranslation();
  const { accounts, error } = useGoogle();
  const [adding, setAdding] = useState(false);
  const off = server?.enabled === false;
  return (
    <>
      <Collection
        title={t('google.accounts.title')}
        note={t('google.accounts.intro')}
        newLabel={t('google.accounts.add')}
        onNew={
          off || !server
            ? undefined
            : () => {
                setAdding(true);
              }
        }
        pending={accounts === undefined}
        error={<ConnectorError error={error} />}
        empty={
          accounts?.length === 0 &&
          (off
            ? { title: t('google.accounts.off'), body: t('google.accounts.offBody') }
            : { title: t('google.accounts.none'), body: t('google.accounts.noneBody') })
        }
      >
        {server && accounts?.map((c) => <Account key={c.id} server={server} connection={c} />)}
      </Collection>
      {adding && server && (
        <AddGoogleAccount
          server={server}
          returnTo={here}
          onClose={() => {
            setAdding(false);
          }}
        />
      )}
    </>
  );
}

/** One Google account: since when, what Aiyori may use of it, and
 * disconnecting it, which revokes Aiyori's access at Google. */
function Account({
  server,
  connection,
}: {
  server: ConnectorServer;
  connection: ConnectorConnection;
}) {
  const { t, i18n } = useTranslation();
  const zone = useTimeZone();
  const disconnect = useDisconnect(connection.id);
  const update = useUpdateConnection(connection.id);
  const grant = useConnectGoogle();
  const id = useId();
  const since = new Date(connection.connectedAt).toLocaleDateString(
    regional(i18n.language),
    zoned(zone),
  );
  const granted = connection.granted ?? [];
  return (
    <RecordCard layout="row" title={connection.account} heading={3}>
      <RecordDetail>{t('google.accounts.since', { since })}</RecordDetail>
      <RecordActions>
        <Button
          variant="danger"
          size="sm"
          aria-label={t('google.accounts.disconnect', { account: connection.account })}
          disabled={disconnect.isPending}
          onClick={() => {
            disconnect.mutate();
          }}
        >
          {t('connectors.short.disconnect')}
        </Button>
      </RecordActions>
      <RecordBody>
        <Stack>
          {server.accesses.map((a) =>
            granted.includes(a) ? (
              <Switch
                key={a}
                id={`${id}-${a}`}
                on={connection.accesses.includes(a)}
                onToggle={(on) => {
                  update.mutate(
                    on ? [...connection.accesses, a] : connection.accesses.filter((x) => x !== a),
                  );
                }}
                title={t(`google.accounts.access.${a}`)}
                layout="row"
                disabled={update.isPending}
              />
            ) : (
              <Stack key={a} gap={8}>
                <p>{t(`google.accounts.access.${a}`)}</p>
                <div>
                  <Button
                    size="sm"
                    aria-label={t('google.accounts.grantAccess', {
                      access: t(`google.accounts.access.${a}`),
                      account: connection.account,
                    })}
                    loading={grant.isPending}
                    onClick={() => {
                      grant.connect([a], { account: connection.account, returnTo: here });
                    }}
                  >
                    {t('google.accounts.grant')}
                  </Button>
                </div>
              </Stack>
            ),
          )}
          <ConnectorError error={update.error ?? grant.error ?? disconnect.error} />
        </Stack>
      </RecordBody>
    </RecordCard>
  );
}
