// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { ConfirmDialog } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { DangerPanel } from '../../../ui/page/dialogs';
import { ErrorText } from '../../../ui/ErrorText';
import { type SignOnProvider, useDeleteProvider, useProviderRemoval } from './signOnQueries';

/** Removing a provider, after a confirmation that says what goes with it
 * for good: its links, and the people left without a way in
 * (getSignOnProviderRemoval). */
export function RemoveProvider({
  provider,
  onRemoved,
}: {
  provider: SignOnProvider;
  onRemoved: () => void;
}) {
  const { t } = useTranslation();
  const remove = useDeleteProvider();
  const [confirming, setConfirming] = useState(false);
  const removal = useProviderRemoval(provider.id, confirming);
  const body = removal.data
    ? [
        t('identity.signOn.admin.removeBody'),
        t('identity.signOn.admin.removeLinks', { count: removal.data.links }),
        t('identity.signOn.admin.removePeople', { count: removal.data.peopleWithoutWayIn }),
      ].join(' ')
    : t('identity.signOn.admin.removeCounting');
  return (
    <DangerPanel
      actions={[
        {
          title: t('identity.signOn.admin.remove', { name: provider.name }),
          body: t('identity.signOn.admin.removeBody'),
          onClick: () => {
            setConfirming(true);
          },
        },
      ]}
    >
      <ErrorText error={remove.error ?? removal.error} />
      <ConfirmDialog
        open={confirming}
        tone="danger"
        title={t('identity.signOn.admin.removeTitle', { name: provider.name })}
        body={body}
        confirmLabel={t('identity.signOn.admin.removeConfirm')}
        cancelLabel={t('identity.signOn.admin.cancel')}
        busy={remove.isPending || !removal.data}
        onConfirm={() => {
          remove.mutate(provider.id, {
            onSuccess: onRemoved,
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
