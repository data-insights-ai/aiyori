// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Dialog, DialogFooter, Stack, TextField } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ConnectorError } from './ConnectorError';
import { type ConnectionSide, type ConnectorServer, useConnectWithToken } from './connectorQueries';

/** Enters the credential of a server that takes one, such as an outside
 * agent's API key, for a side: it is stored sealed and never shown again. */
export function TokenDialog({
  server,
  side,
  ownerId,
  onClose,
}: {
  server: ConnectorServer;
  side: ConnectionSide;
  ownerId: string | undefined;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const connect = useConnectWithToken();
  const [token, setToken] = useState('');
  return (
    <Dialog
      open
      title={t('connectors.tokenTitle', { name: server.title })}
      closeLabel={t('connectors.cancel')}
      placement="side"
      size="sm"
      onClose={onClose}
      onSubmit={(event) => {
        event.preventDefault();
        connect.mutate(
          {
            serverId: server.id,
            side,
            token: token.trim(),
            ...(ownerId && side === 'channel' ? { ownerId } : {}),
          },
          { onSuccess: onClose },
        );
      }}
    >
      <Stack variant="form">
        <p className="hint">{t('connectors.tokenIntro')}</p>
        <TextField
          id={id}
          label={t('connectors.token')}
          type="password"
          autoComplete="off"
          value={token}
          maxLength={8192}
          required
          onChange={(event) => {
            setToken(event.target.value);
          }}
        />
        <ConnectorError error={connect.error} />
      </Stack>
      <DialogFooter>
        <Button variant="secondary" onClick={onClose}>
          {t('connectors.cancel')}
        </Button>
        <Button type="submit" loading={connect.isPending}>
          {t('connectors.saveToken')}
        </Button>
      </DialogFooter>
    </Dialog>
  );
}
