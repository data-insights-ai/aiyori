// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, ConfirmDialog, Stack, Toolbar } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { useSetUpEncryption } from '..';
import { ignore } from './BackupFactors';
import { PasskeyError } from './Restore';

/** Resetting the person's keys: a new identity key and a new key backup;
 * every device of theirs leaves the encrypted groups, and the people in
 * them see a changed key. For a backup nobody can open any more, or a
 * recovery code someone else saw: renewing the code is not enough then,
 * since a copy of the database from before keeps the old backup, which
 * the old code opens, with the identity key in it. */
export function ResetKeys({
  setUp,
  onCode,
}: {
  setUp: ReturnType<typeof useSetUpEncryption>;
  onCode: (code: string) => void;
}) {
  const { t } = useTranslation();
  const [asking, setAsking] = useState(false);
  return (
    <Stack gap={12}>
      <h3>{t('encryption.settings.resetTitle')}</h3>
      <p className="hint">{t('encryption.settings.resetIntro')}</p>
      <PasskeyError error={setUp.error} />
      <Toolbar>
        <Button
          variant="danger"
          onClick={() => {
            setAsking(true);
          }}
        >
          {t('encryption.settings.reset')}
        </Button>
      </Toolbar>
      <ConfirmDialog
        open={asking}
        tone="danger"
        title={t('encryption.settings.resetConfirmTitle')}
        body={t('encryption.settings.resetConfirmBody')}
        confirmLabel={t('encryption.settings.reset')}
        cancelLabel={t('ui.cancel')}
        busy={setUp.isPending}
        onConfirm={() => {
          void setUp
            .mutateAsync({ reset: true })
            .then(onCode, ignore)
            .finally(() => {
              setAsking(false);
            });
        }}
        onClose={() => {
          setAsking(false);
        }}
      />
    </Stack>
  );
}
