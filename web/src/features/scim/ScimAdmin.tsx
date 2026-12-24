// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  ConfirmDialog,
  CopyValue,
  Fact,
  FactList,
  RecordDetail,
  RecordStatus,
  Select,
  Stack,
  StatusPill,
  TextLink,
} from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { Collection, RecordRow, useCreating, useOpened } from '../../ui/lists/collection';
import { DangerPanel, FormDialog, SideDialog } from '../../ui/page/dialogs';
import { ErrorText } from '../../ui/ErrorText';
import { useDate } from '../people';
import { useSignOnProviders } from '../identity/signon';
import { AdoptAccount } from './AdoptAccount';
import {
  type ScimConnection,
  useConnect,
  useDisconnect,
  useRotateToken,
  useScimConnections,
} from './queries';

/** Whether the provider's last request was refused. */
const failing = (c: ScimConnection) =>
  c.lastErrorAt !== undefined && c.lastErrorAt === c.lastSyncAt;

/** /admin/provisioning: each sign-on provider's provisioning (SCIM), its
 * endpoint and token for the provider's console and its last sync. */
export function ScimAdminPage() {
  const { t } = useTranslation();
  const date = useDate();
  const connections = useScimConnections();
  const creating = useCreating();
  const opened = useOpened<string>();
  const [token, setToken] = useState<string>();
  const open = connections.data?.find((c) => c.providerId === opened.opened);
  return (
    <Stack gap={16}>
      <Collection
        error={<ErrorText error={connections.error} />}
        title={t('scim.title')}
        note={t('scim.intro')}
        newLabel={t('scim.connect')}
        onNew={creating.start}
        pending={connections.isPending}
        empty={
          connections.data?.length === 0 && { title: t('scim.none'), body: t('scim.noneBody') }
        }
      >
        {connections.data?.map((c) => (
          <RecordRow
            key={c.providerId}
            title={c.providerName}
            onOpen={() => {
              setToken(undefined);
              opened.open(c.providerId);
            }}
          >
            <RecordDetail>
              {c.lastSyncAt
                ? t('scim.lastSync', { when: date(c.lastSyncAt) })
                : t('scim.neverSynced')}
            </RecordDetail>
            {failing(c) && (
              <RecordStatus>
                <StatusPill tone="warn">{t('scim.refused')}</StatusPill>
              </RecordStatus>
            )}
          </RecordRow>
        ))}
      </Collection>
      {open && (
        <ConnectionDialog
          connection={open}
          token={token}
          onToken={setToken}
          onClose={opened.close}
        />
      )}
      {creating.opened && (
        <NewConnection
          connected={connections.data?.map((c) => c.providerId) ?? []}
          onClose={creating.close}
          onCreated={(providerId, shown) => {
            creating.close();
            setToken(shown);
            opened.open(providerId);
          }}
        />
      )}
    </Stack>
  );
}

/** Connects one of the providers that has no provisioning yet. */
function NewConnection({
  connected,
  onClose,
  onCreated,
}: {
  connected: readonly string[];
  onClose: () => void;
  onCreated: (providerId: string, token: string) => void;
}) {
  const { t } = useTranslation();
  const providers = useSignOnProviders();
  const connect = useConnect();
  const free = providers.data?.filter((p) => !connected.includes(p.id)) ?? [];
  const [providerId, setProviderId] = useState('');
  const chosen = providerId || free[0]?.id || '';
  return (
    <FormDialog
      eyebrow={t('scim.title')}
      title={t('scim.connect')}
      submitLabel={t('scim.connectSubmit')}
      pending={connect.isPending}
      // Without a free provider there is nothing to connect: the text says
      // where one is added.
      canSubmit={chosen !== ''}
      onClose={onClose}
      onSubmit={() => {
        connect.mutate(chosen, {
          onSuccess: (c) => {
            onCreated(c.connection.providerId, c.token);
          },
        });
      }}
    >
      {free.length === 0 ? (
        providers.isSuccess && (
          <>
            <p>{t('scim.noProvider')}</p>
            <TextLink render={<Link to="/admin/sign-on" onClick={onClose} />}>
              {t('scim.toSignOn')}
            </TextLink>
          </>
        )
      ) : (
        <Select
          id="scim-provider"
          label={t('scim.provider')}
          hint={t('scim.providerHint')}
          value={chosen}
          onChange={(event) => {
            setProviderId(event.target.value);
          }}
        >
          {free.map((p) => (
            <option key={p.id} value={p.id}>
              {p.name}
            </option>
          ))}
        </Select>
      )}
      <ErrorText error={providers.error ?? connect.error} conflict={t('scim.conflict')} />
    </FormDialog>
  );
}

/** One connection: what to enter at the provider, its state, a new
 * token (shown once), adopting an account and removing it. */
function ConnectionDialog({
  connection,
  token,
  onToken,
  onClose,
}: {
  connection: ScimConnection;
  token: string | undefined;
  onToken: (token: string) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const date = useDate();
  const rotate = useRotateToken();
  const copy = (value: string) => (
    <CopyValue
      value={value}
      copyLabel={t('identity.copy')}
      copiedLabel={t('identity.copied')}
      failedLabel={t('ui.copyFailed')}
      mono
    />
  );
  return (
    <SideDialog
      eyebrow={t('scim.title')}
      title={connection.providerName}
      lede={t('scim.lede')}
      onClose={onClose}
    >
      <Stack gap={24}>
        <FactList layout="stacked">
          <Fact label={t('scim.endpoint')}>{copy(connection.endpoint)}</Fact>
          {token && <Fact label={t('scim.token')}>{copy(token)}</Fact>}
          <Fact label={t('scim.tokenEnds')}>
            {connection.tokenExpiresAt ? date(connection.tokenExpiresAt) : t('scim.tokenRevoked')}
          </Fact>
          <Fact label={t('scim.lastSyncLabel')}>
            {connection.lastSyncAt ? date(connection.lastSyncAt) : t('scim.neverSynced')}
          </Fact>
          {connection.lastError && connection.lastErrorAt && (
            <Fact label={t('scim.lastError', { when: date(connection.lastErrorAt) })} mono>
              {connection.lastError}
            </Fact>
          )}
        </FactList>
        {token && <p>{t('scim.tokenOnce')}</p>}
        <div>
          <Button
            onClick={() => {
              rotate.mutate(connection.providerId, {
                onSuccess: (c) => {
                  onToken(c.token);
                },
              });
            }}
            disabled={rotate.isPending}
          >
            {t('scim.rotate')}
          </Button>
        </div>
        <ErrorText error={rotate.error} />
        <AdoptAccount providerId={connection.providerId} />
        <Disconnect connection={connection} onGone={onClose} />
      </Stack>
    </SideDialog>
  );
}

function Disconnect({ connection, onGone }: { connection: ScimConnection; onGone: () => void }) {
  const { t } = useTranslation();
  const remove = useDisconnect();
  const [confirming, setConfirming] = useState(false);
  return (
    <DangerPanel
      actions={[
        {
          title: t('scim.remove', { name: connection.providerName }),
          body: t('scim.removeBody'),
          onClick: () => {
            setConfirming(true);
          },
        },
      ]}
    >
      <ErrorText error={remove.error} />
      <ConfirmDialog
        open={confirming}
        tone="danger"
        title={t('scim.removeTitle', { name: connection.providerName })}
        body={t('scim.removeBody')}
        confirmLabel={t('scim.removeConfirm')}
        cancelLabel={t('scim.cancel')}
        busy={remove.isPending}
        onConfirm={() => {
          remove.mutate(connection.providerId, {
            onSuccess: onGone,
            onSettled: () => {
              setConfirming(false);
            },
          });
        }}
        onClose={() => {
          setConfirming(false);
        }}
      />
    </DangerPanel>
  );
}
