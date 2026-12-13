// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Panel,
  RecordActions,
  RecordCard,
  Stack,
  TextField,
  Toolbar,
} from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { toBase64 } from '../crypto';
import {
  useDeviceName,
  useAddBackupPasskey,
  useBackupPasskeys,
  useRemoveBackupPasskey,
  useRenewRecoveryCode,
} from '..';
import { PasskeyError } from './Restore';

/** A recovery code, shown once: nobody can show it again. The person
 * types its last group back, so it is written down before it goes. */
export function RecoveryCode({ code, onDone }: { code: string; onDone: () => void }) {
  const { t } = useTranslation();
  const [typed, setTyped] = useState('');
  const [wrong, setWrong] = useState(false);
  const last = code.split('-').at(-1) ?? code;
  return (
    <Panel title={t('encryption.settings.codeTitle')}>
      <form
        onSubmit={(event) => {
          event.preventDefault();
          if (typed.trim().toUpperCase() === last.toUpperCase()) onDone();
          else setWrong(true);
        }}
      >
        <Stack gap={16}>
          <p>{t('encryption.settings.codeIntro')}</p>
          <code className="sealed-fingerprint" aria-label={t('encryption.settings.code')}>
            {code}
          </code>
          <TextField
            id="encryption-code-confirm"
            label={t('encryption.settings.codeConfirm')}
            value={typed}
            autoComplete="off"
            spellCheck={false}
            required
            {...(wrong
              ? { hint: t('encryption.settings.codeMismatch'), hintTone: 'error' as const }
              : {})}
            onChange={(event) => {
              setTyped(event.target.value);
              setWrong(false);
            }}
          />
          <Toolbar>
            <Button type="submit">{t('encryption.settings.codeSaved')}</Button>
          </Toolbar>
        </Stack>
      </form>
    </Panel>
  );
}

/** A failed mutation shows through its error; the code goes on through
 * the promise, as the settings may re-render without this part first. */
export const ignore = () => undefined;

/** The name of a new passkey, this browser's by default, so the person
 * tells their passkeys apart. */
export function PasskeyName({
  id,
  value,
  onChange,
}: {
  id: string;
  value: string;
  onChange: (name: string) => void;
}) {
  const { t } = useTranslation();
  return (
    <TextField
      id={id}
      label={t('encryption.settings.passkeyName')}
      hint={t('encryption.settings.passkeyNameHint')}
      value={value}
      maxLength={100}
      onChange={(event) => {
        onChange(event.target.value);
      }}
    />
  );
}

/** The passkeys that open the backup and the recovery code: adding one,
 * removing one (confirmed with another) and renewing the code, each of
 * the last two with a new code. */
export function BackupPasskeys({ onCode }: { onCode: (code: string) => void }) {
  const { t } = useTranslation();
  const passkeys = useBackupPasskeys(true);
  const add = useAddBackupPasskey(t('encryption.passkeyLabel'));
  const remove = useRemoveBackupPasskey();
  const renew = useRenewRecoveryCode();
  const all = passkeys.data ?? [];
  const device = useDeviceName();
  const [name, setName] = useState(device);
  return (
    <Stack gap={16}>
      <h3>{t('encryption.settings.factors')}</h3>
      <p className="hint">{t('encryption.settings.factorsIntro')}</p>
      <PasskeyError error={add.error ?? remove.error ?? renew.error} />
      {all.map((p, i) => {
        const title =
          p.name ||
          t('encryption.settings.passkey', { n: i + 1, id: toBase64(p.credentialId).slice(0, 8) });
        return (
          <RecordCard key={toBase64(p.credentialId)} layout="row" title={title}>
            {all.length > 1 && (
              <RecordActions>
                <Button
                  variant="secondary"
                  size="sm"
                  aria-label={t('encryption.settings.removePasskey', { name: title })}
                  loading={remove.isPending}
                  onClick={() => {
                    void remove.mutateAsync(p.credentialId).then(onCode, ignore);
                  }}
                >
                  {t('ui.remove')}
                </Button>
              </RecordActions>
            )}
          </RecordCard>
        );
      })}
      <PasskeyName id="encryption-new-passkey" value={name} onChange={setName} />
      <Toolbar>
        <Button
          variant="secondary"
          loading={add.isPending}
          onClick={() => {
            add.mutate(name);
          }}
        >
          {t('encryption.settings.addPasskey')}
        </Button>
        <Button
          variant="secondary"
          loading={renew.isPending}
          onClick={() => {
            void renew.mutateAsync(undefined).then(onCode, ignore);
          }}
        >
          {t('encryption.settings.renewCode')}
        </Button>
      </Toolbar>
    </Stack>
  );
}
