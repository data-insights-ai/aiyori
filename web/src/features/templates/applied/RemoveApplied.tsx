// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Checkbox, Stack } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { ConfirmedRemoval } from '../../../ui/page/dialogs';
import { type Applied, type Removal, useRemoveApplied } from '../queries';

/**
 * Removing an applied template, asked first: it deletes the workflows
 * and skills it created, takes the assistant out of the channel where
 * applying added it, and disables an assistant it created unless the
 * person keeps it. A channel it created stays unless the person archives
 * it. `onRemoved` gets what became of each part.
 */
export function RemoveApplied({
  applied,
  onRemoved,
}: {
  applied: Applied;
  onRemoved: (removal: Removal) => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const remove = useRemoveApplied(applied.id);
  const [keep, setKeep] = useState(false);
  const [archive, setArchive] = useState(false);
  // Only an assistant the template created is disabled; one that existed
  // stays as it was, so there is nothing to choose.
  const created = applied.parts.some((p) => p.kind === 'agent' && p.created);
  const channels = applied.parts.some((p) => p.kind === 'channel' && p.created);
  return (
    <ConfirmedRemoval
      title={t('templates.removal.title')}
      body={t(created && !keep ? 'templates.removal.bodyDisables' : 'templates.removal.body')}
      label={t('templates.removal.action')}
      confirmLabel={t('templates.removal.confirm')}
      pending={remove.isPending}
      choice={
        (created || channels) && (
          <Stack gap={8}>
            {created && (
              <Checkbox
                id={`${id}-keep`}
                label={t('templates.removal.keepAgent')}
                checked={keep}
                onChange={(e) => {
                  setKeep(e.target.checked);
                }}
              />
            )}
            {channels && (
              <Checkbox
                id={`${id}-archive`}
                label={t('templates.removal.archiveChannels')}
                checked={archive}
                onChange={(e) => {
                  setArchive(e.target.checked);
                }}
              />
            )}
          </Stack>
        )
      }
      error={<ErrorText error={remove.error} />}
      remove={(close) => {
        remove.mutate(
          { keepAgent: keep, archiveChannels: archive },
          {
            onSuccess: (removal) => {
              close();
              onRemoved(removal);
            },
          },
        );
      }}
    />
  );
}
