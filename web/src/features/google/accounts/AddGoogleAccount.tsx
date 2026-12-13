// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { ChoiceGroup } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { FormDialog } from '../../../ui/page/dialogs';
import { ConnectorError, type ConnectorServer, useOwnApps } from '../../connectors';
import { useConnectGoogle } from '../googleQueries';

/** The accesses that let Aiyori change or send, which the person ticks
 * themself: Google's consent screen asks for the least by default. */
const changing = new Set([
  'calendarWrite',
  'driveWrite',
  'documents',
  'personalMailSend',
  'personalMailModify',
]);

/**
 * Add Google account: the person ticks what Aiyori may use of the account
 * and continues to Google, which asks them to sign in (another account
 * than one connected adds a second) and to confirm each access; Aiyori
 * uses what they ticked and Google granted. What reads is ticked to
 * start with, what changes is not. Calls with /meet need no
 * access of these. Where the admin lets people use their own Google apps
 * and the person added one, they choose which app signs in: an account
 * the organization's app does not serve (a private Gmail) needs theirs.
 */
export function AddGoogleAccount({
  server,
  returnTo,
  onClose,
}: {
  server: ConnectorServer;
  returnTo: string;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const [accesses, setAccesses] = useState<string[]>(() =>
    server.accesses.filter((a) => !changing.has(a)),
  );
  const connect = useConnectGoogle();
  const apps = (useOwnApps(server.ownApps).data ?? []).filter((a) => a.serverId === server.id);
  const [app, setApp] = useState('');
  return (
    <FormDialog
      title={t('google.accounts.addTitle')}
      lede={t('google.accounts.addLede')}
      submitLabel={t('google.accounts.addSubmit')}
      pending={connect.isPending}
      canSubmit={connect.ready}
      onSubmit={() => {
        connect.connect(accesses, { returnTo, ...(app ? { appId: app } : {}) });
      }}
      onClose={onClose}
    >
      <ChoiceGroup
        multiple
        name={`${id}-accesses`}
        legend={t('google.accounts.accessLegend')}
        hint={t('google.accounts.accessHint')}
        options={server.accesses.map((a) => ({
          value: a,
          label: t(`google.accounts.access.${a}`),
        }))}
        value={accesses}
        onChange={(value) => {
          setAccesses(value);
        }}
      />
      {server.ownApps && apps.length > 0 && (
        <ChoiceGroup
          name={`${id}-app`}
          legend={t('google.accounts.appLegend')}
          value={app}
          onChange={(value) => {
            setApp(value);
          }}
          options={[
            { value: '', label: t('google.accounts.appOrganization') },
            ...apps.map((a) => ({
              value: a.id,
              label: t('google.accounts.appOwn', { clientId: a.clientId }),
            })),
          ]}
        />
      )}
      <ConnectorError error={connect.error} />
    </FormDialog>
  );
}
