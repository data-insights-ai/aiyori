// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, ConfirmDialog, Fact, FactList, Panel, Stack, Toolbar } from '@data-insights-ai/ui';
import { Download } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { DangerPanel } from '../../../ui/page/dialogs';
import { ErrorText } from '../../../ui/ErrorText';
import { exportUrl, useDeleteMyAccount, useRetentionPolicy, useDays } from '..';

/** /settings/privacy: how long the workspace keeps what, what a link
 * preview fetches, the person's data as a file, and deleting their account. */
export function PrivacyPage() {
  const { t } = useTranslation();
  return (
    <Stack>
      <p className="hint">{t('compliance.privacy.intro')}</p>
      <KeptPanel />
      <Panel title={t('compliance.previews.title')} heading={3}>
        <p className="hint">{t('compliance.previews.hint')}</p>
      </Panel>
      <Panel title={t('compliance.export.title')} heading={3}>
        <Stack gap={12}>
          <p className="hint">{t('compliance.export.hint')}</p>
          <Toolbar>
            <Button variant="secondary" render={<a href={exportUrl} download />}>
              <Download aria-hidden />
              {t('compliance.export.download')}
            </Button>
          </Toolbar>
        </Stack>
      </Panel>
      <DeletePanel />
    </Stack>
  );
}

/** The workspace's periods, so a person knows what is kept how long. */
function KeptPanel() {
  const { t } = useTranslation();
  const policy = useRetentionPolicy();
  const days = useDays();
  const p = policy.data;
  return (
    <Panel title={t('compliance.kept.title')} heading={3}>
      <ErrorText error={policy.error} />
      {p && (
        <FactList layout="pairs">
          <Fact label={t('compliance.kept.messages')}>{days(p.messageDays)}</Fact>
          <Fact label={t('compliance.kept.notifications')}>
            {t('compliance.kept.notificationsValue', {
              read: days(p.notificationReadDays),
              all: days(p.notificationDays),
            })}
          </Fact>
          <Fact label={t('compliance.kept.runs')}>{days(p.assistantRunDays)}</Fact>
          <Fact label={t('compliance.kept.audit')}>{days(p.auditDays)}</Fact>
        </FactList>
      )}
    </Panel>
  );
}

/** Deleting one's account, after a confirmation; a session signed in
 * more than 10 minutes ago confirms who it is first (freshly). */
function DeletePanel() {
  const { t } = useTranslation();
  const [asking, setAsking] = useState(false);
  const remove = useDeleteMyAccount();
  return (
    <DangerPanel
      actions={[
        {
          title: t('compliance.delete.title'),
          body: t('compliance.delete.hint'),
          label: t('compliance.delete.button'),
          onClick: () => {
            setAsking(true);
          },
        },
      ]}
    >
      <ErrorText error={remove.error} invalid={t('compliance.delete.lastAdmin')} />
      <ConfirmDialog
        open={asking}
        tone="danger"
        title={t('compliance.delete.confirmTitle')}
        body={t('compliance.delete.confirmBody')}
        confirmLabel={t('compliance.delete.confirm')}
        cancelLabel={t('compliance.cancel')}
        onConfirm={() => {
          // One question at a time: a stale session asks next to confirm
          // it's you (freshly), and the panel shows what failed.
          setAsking(false);
          remove.mutate();
        }}
        onClose={() => {
          setAsking(false);
        }}
      />
    </DangerPanel>
  );
}
