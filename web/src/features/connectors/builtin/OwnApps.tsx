// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  CopyValue,
  Fact,
  FactList,
  RecordActions,
  RecordCard,
  RecordDetail,
  Stack,
  TextField,
  TextLink,
} from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { FormDialog } from '../../../ui/page/dialogs';
import { Collection } from '../../../ui/lists/collection';
import { ConnectorError } from '../ConnectorError';
import type { ConnectorServer } from '../connectorQueries';
import type { BuiltinConnectorPanel } from '../../slots';
import {
  type OwnApp,
  useAddOwnApp,
  useOwnApps,
  useRemoveOwnApp,
  useReplaceOwnAppSecret,
} from './ownAppQueries';

/**
 * Settings → Connectors, the person's own apps at a built-in connector's
 * provider: for an account the organization's app does not serve. Each
 * shows its client ID and the accounts connected with it; its secret is
 * never shown again, only replaced. Shown while the admin lets people use
 * their own apps. What only that provider has (the handbook's page on
 * registering an app, where its secret is found) comes from the
 * connector's panel (`BuiltinConnectorPanel.ownApps`).
 */
export function OwnApps({
  server,
  provider,
}: {
  server: ConnectorServer;
  provider?: BuiltinConnectorPanel['ownApps'];
}) {
  const { t } = useTranslation();
  const texts: Texts = {
    connector: server.title,
    guide: provider?.guide,
    secretHint: t(provider?.secretHint ?? 'connectors.ownApps.secretHint', {
      connector: server.title,
    }),
  };
  const apps = useOwnApps();
  const [adding, setAdding] = useState(false);
  const mine = apps.data?.filter((a) => a.serverId === server.id);
  return (
    <>
      <Collection
        title={t('connectors.ownApps.title', { connector: texts.connector })}
        note={t(provider?.intro ?? 'connectors.ownApps.intro', { connector: texts.connector })}
        newLabel={t('connectors.ownApps.add')}
        onNew={() => {
          setAdding(true);
        }}
        pending={mine === undefined}
        error={<ErrorText error={apps.error} />}
        empty={
          mine?.length === 0 && {
            title: t('connectors.ownApps.none'),
            body: t('connectors.ownApps.noneBody'),
          }
        }
      >
        {mine?.map((a) => (
          <App key={a.id} app={a} texts={texts} />
        ))}
      </Collection>
      {adding && (
        <AddOwnApp
          server={server}
          texts={texts}
          onClose={() => {
            setAdding(false);
          }}
        />
      )}
    </>
  );
}

/** What the dialogs say of the provider: its name, the handbook's page on
 * registering an app there, if any, and where its secret is found. */
interface Texts {
  connector: string;
  guide: string | undefined;
  secretHint: string;
}

/** One app: its client, the accounts connected with it, replacing its
 * secret and removing it, which waits until no account uses it. */
function App({ app, texts }: { app: OwnApp; texts: Texts }) {
  const { t } = useTranslation();
  const remove = useRemoveOwnApp(app.id);
  const [replacing, setReplacing] = useState(false);
  return (
    <RecordCard layout="row" title={app.clientId} heading={3}>
      <RecordDetail>
        {app.accounts.length > 0
          ? t('connectors.ownApps.usedBy', { accounts: app.accounts.join(', ') })
          : t('connectors.ownApps.unused')}
      </RecordDetail>
      <RecordActions>
        <Button
          size="sm"
          variant="secondary"
          onClick={() => {
            setReplacing(true);
          }}
        >
          {t('connectors.ownApps.replace')}
        </Button>
        <Button
          size="sm"
          variant="danger"
          aria-label={t('connectors.ownApps.removeApp', { clientId: app.clientId })}
          disabled={remove.isPending || app.accounts.length > 0}
          onClick={() => {
            remove.mutate();
          }}
        >
          {t('connectors.ownApps.remove')}
        </Button>
      </RecordActions>
      <ErrorText error={remove.error} />
      {replacing && (
        <ReplaceSecret
          texts={texts}
          app={app}
          onClose={() => {
            setReplacing(false);
          }}
        />
      )}
    </RecordCard>
  );
}

/** Adds an app the person registered at the provider: the redirect URI it
 * must name, its client ID and its secret, which is stored sealed. */
function AddOwnApp({
  server,
  texts,
  onClose,
}: {
  server: ConnectorServer;
  texts: Texts;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const add = useAddOwnApp();
  const [clientId, setClientId] = useState('');
  const [secret, setSecret] = useState('');
  const { connector } = texts;
  return (
    <FormDialog
      title={t('connectors.ownApps.addTitle', { connector })}
      lede={t('connectors.ownApps.addLede', { connector })}
      submitLabel={t('connectors.ownApps.save')}
      pending={add.isPending}
      canSubmit={clientId.trim() !== '' && secret.trim() !== ''}
      onSubmit={() => {
        add.mutate(
          { serverId: server.id, clientId: clientId.trim(), clientSecret: secret.trim() },
          { onSuccess: onClose },
        );
      }}
      onClose={onClose}
    >
      <Stack variant="form">
        {texts.guide && (
          <TextLink href={texts.guide} trail="external">
            {t('connectors.ownApps.guide', { connector })}
          </TextLink>
        )}
        {server.redirectUri && (
          <FactList layout="stacked">
            <Fact label={t('connectors.ownApps.redirect', { connector })}>
              <CopyValue
                value={server.redirectUri}
                copyLabel={t('connectors.ownApps.copyRedirect')}
                copiedLabel={t('connectors.ownApps.copied')}
                failedLabel={t('ui.copyFailed')}
                mono
              />
            </Fact>
          </FactList>
        )}
        <TextField
          id={`${id}-client`}
          label={t('connectors.ownApps.clientId')}
          autoComplete="off"
          value={clientId}
          maxLength={255}
          required
          onChange={(event) => {
            setClientId(event.target.value);
          }}
        />
        <SecretField value={secret} hint={texts.secretHint} onChange={setSecret} />
        <ConnectorError error={add.error} />
      </Stack>
    </FormDialog>
  );
}

/** Replaces an app's secret after the person rotated it at the provider. */
function ReplaceSecret({
  app,
  texts,
  onClose,
}: {
  app: OwnApp;
  texts: Texts;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const replace = useReplaceOwnAppSecret(app.id);
  const [secret, setSecret] = useState('');
  return (
    <FormDialog
      title={t('connectors.ownApps.replaceTitle', { clientId: app.clientId })}
      submitLabel={t('connectors.ownApps.save')}
      pending={replace.isPending}
      canSubmit={secret.trim() !== ''}
      onSubmit={() => {
        replace.mutate(secret.trim(), { onSuccess: onClose });
      }}
      onClose={onClose}
    >
      <SecretField value={secret} hint={texts.secretHint} onChange={setSecret} />
      <ErrorText error={replace.error} />
    </FormDialog>
  );
}

/** An app's client secret, typed and never shown again; `hint` says where
 * the provider shows it. */
function SecretField({
  value,
  hint,
  onChange,
}: {
  value: string;
  hint: string;
  onChange: (value: string) => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  return (
    <TextField
      id={id}
      label={t('connectors.ownApps.clientSecret')}
      hint={hint}
      type="password"
      autoComplete="off"
      value={value}
      maxLength={255}
      required
      onChange={(event) => {
        onChange(event.target.value);
      }}
    />
  );
}
