// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Loading,
  Notice,
  NoticeBody,
  NoticeTitle,
  Panel,
  Stack,
  Toolbar,
} from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import type { BackupState } from '../crypto';
import { useDeviceName, useEncryptionStatus, useSetUpEncryption } from '..';
import { BackupPasskeys, PasskeyName, RecoveryCode, ignore } from './BackupFactors';
import { PasskeyError, Restore } from './Restore';
import { ResetKeys } from './ResetKeys';
import '../channel/encryption.css';

/** Settings › Encryption: setting up the keys of end-to-end encrypted
 * channels, opening the key backup on this device, the recovery code and
 * the passkeys that open the backup (ADR 0006). */
export function EncryptionSettings() {
  const { t } = useTranslation();
  const status = useEncryptionStatus();
  // Held here: the status says keys exist before the set-up is done, and
  // the set-up stays on screen until its recovery code is shown.
  const setUp = useSetUpEncryption(t('encryption.passkeyLabel'));
  const [code, setCode] = useState<string>();
  if (code)
    return (
      <RecoveryCode
        code={code}
        onDone={() => {
          setCode(undefined);
        }}
      />
    );
  if (status.isPending) return <Loading label={t('encryption.loading')} />;
  const s = status.data;
  return (
    <Panel title={t('encryption.settings.title')}>
      <Stack gap={24}>
        <p className="hint">{t('encryption.settings.intro')}</p>
        {s === undefined ? (
          // Whether there are keys is not known: nothing to set up yet.
          <ErrorText error={status.error} />
        ) : !s.keys || setUp.isPending ? (
          <SetUp setUp={setUp} onCode={setCode} />
        ) : (
          <>
            {s.device ? <Backup state={s.backup} onCode={setCode} /> : <Restore />}
            <ResetKeys setUp={setUp} onCode={setCode} />
          </>
        )}
      </Stack>
    </Panel>
  );
}

/** The backup of an enrolled device: its factors, or why it takes
 * nothing now. */
function Backup({ state, onCode }: { state: BackupState; onCode: (code: string) => void }) {
  const { t } = useTranslation();
  if (state === 'stale')
    return (
      <Notice variant="line" tone="warn">
        <NoticeTitle>{t('encryption.settings.stale')}</NoticeTitle>
        <NoticeBody>
          <Restore />
        </NoticeBody>
      </Notice>
    );
  return (
    <>
      {state === 'full' && (
        <Notice variant="line" tone="warn">
          <NoticeTitle>{t('encryption.settings.full')}</NoticeTitle>
          <NoticeBody>{t('encryption.settings.fullHint')}</NoticeBody>
        </Notice>
      )}
      <BackupPasskeys onCode={onCode} />
    </>
  );
}

function SetUp({
  setUp,
  onCode,
}: {
  setUp: ReturnType<typeof useSetUpEncryption>;
  onCode: (code: string) => void;
}) {
  const { t } = useTranslation();
  const device = useDeviceName();
  const [name, setName] = useState(device);
  return (
    <Stack gap={12}>
      <p>{t('encryption.settings.setUpIntro')}</p>
      <PasskeyName id="encryption-first-passkey" value={name} onChange={setName} />
      <PasskeyError error={setUp.error} />
      <Toolbar>
        <Button
          loading={setUp.isPending}
          onClick={() => {
            void setUp.mutateAsync({ name, reset: false }).then(onCode, ignore);
          }}
        >
          {t('encryption.settings.setUp')}
        </Button>
      </Toolbar>
    </Stack>
  );
}
