// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Stack, TextField, Toolbar } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { PasskeyCancelled, PrfUnsupported } from '../../identity';
import { ErrorText } from '../../../ui/ErrorText';
import { saysError } from '../../../ui/failedChanges';
import { useRestoreEncryption } from '..';

/** Opens the key backup on this device, with a passkey or the code. */
export function Restore() {
  const { t } = useTranslation();
  const restore = useRestoreEncryption();
  const [code, setCode] = useState('');
  return (
    <Stack gap={12}>
      <p>{t('encryption.settings.restoreIntro')}</p>
      <PasskeyError error={restore.error} />
      <Toolbar>
        <Button
          loading={restore.isPending && restore.variables === 'passkey'}
          onClick={() => {
            restore.mutate('passkey');
          }}
        >
          {t('encryption.settings.restorePasskey')}
        </Button>
      </Toolbar>
      <form
        onSubmit={(event) => {
          event.preventDefault();
          restore.mutate({ code: code.trim() });
        }}
      >
        <Stack variant="form">
          <TextField
            id="encryption-recovery-code"
            label={t('encryption.settings.code')}
            value={code}
            autoComplete="off"
            spellCheck={false}
            onChange={(event) => {
              setCode(event.target.value);
            }}
            required
          />
          <Toolbar>
            <Button
              type="submit"
              variant="secondary"
              loading={restore.isPending && restore.variables !== 'passkey'}
            >
              {t('encryption.settings.restoreCode')}
            </Button>
          </Toolbar>
        </Stack>
      </form>
    </Stack>
  );
}

/** What went wrong with a passkey or code; nothing when the person
 * cancelled the browser's dialog. */
export function PasskeyError({ error }: { error: Error | null }) {
  const { t } = useTranslation();
  saysError(error);
  if (!error || error instanceof PasskeyCancelled) return null;
  if (error instanceof PrfUnsupported)
    return (
      <p role="alert" className="hint">
        {t('encryption.settings.prfUnsupported')}
      </p>
    );
  if (error.name === 'OperationError' || /code|passkey|wrap/i.test(error.message))
    return (
      <p role="alert" className="hint">
        {t('encryption.settings.wrongFactor')}
      </p>
    );
  return <ErrorText error={error} />;
}
