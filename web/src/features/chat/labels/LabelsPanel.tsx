// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { ConfirmDialog, TextField } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { type Label, useDeleteLabel, useLabels, useSaveLabel } from './labelQueries';
import { ErrorText } from '../../../ui/ErrorText';
import { Collection, RecordRow, useCreating, useOpened } from '../../../ui/lists/collection';
import { DangerPanel, FormDialog } from '../../../ui/page/dialogs';

/** /admin/labels: the workspace's channel labels ("customer", "project"),
 * which a channel's owners put on their channel and the workspace's
 * workflows reach channels by. "New label" adds one; a row opens it to
 * rename or delete. */
export function LabelsPanel() {
  const { t } = useTranslation();
  const labels = useLabels();
  const creating = useCreating();
  const opened = useOpened<string>();
  const open = labels.data?.find((l) => l.id === opened.opened);
  return (
    <>
      <Collection
        title={t('chat.labels.title')}
        note={t('chat.labels.intro')}
        newLabel={t('chat.labels.new')}
        onNew={creating.start}
        pending={labels.isPending}
        error={<ErrorText error={labels.error} />}
        empty={
          labels.data?.length === 0 && {
            title: t('chat.labels.none'),
            body: t('chat.labels.noneBody'),
          }
        }
      >
        {labels.data?.map((l) => (
          <RecordRow
            key={l.id}
            title={l.name}
            onOpen={() => {
              opened.open(l.id);
            }}
          />
        ))}
      </Collection>
      {open && <LabelDialog label={open} onClose={opened.close} />}
      {creating.opened && <LabelDialog onClose={creating.close} />}
    </>
  );
}

/** Creates a label, or renames `label` and deletes it after a confirmation. */
function LabelDialog({ label, onClose }: { label?: Label; onClose: () => void }) {
  const { t } = useTranslation();
  const id = useId();
  const save = useSaveLabel();
  const remove = useDeleteLabel();
  const [name, setName] = useState(label?.name ?? '');
  const [confirming, setConfirming] = useState(false);
  return (
    <FormDialog
      eyebrow={t('chat.labels.title')}
      title={label ? label.name : t('chat.labels.new')}
      submitLabel={t(label ? 'chat.labels.rename' : 'chat.labels.create')}
      pending={save.isPending}
      canSubmit={name.trim() !== ''}
      onClose={onClose}
      onSubmit={() => {
        save.mutate(
          { ...(label ? { id: label.id } : {}), name: name.trim() },
          { onSuccess: onClose },
        );
      }}
    >
      <TextField
        id={`${id}-name`}
        label={t('chat.labels.name')}
        hint={t('chat.labels.nameHint')}
        maxLength={40}
        value={name}
        onChange={(event) => {
          setName(event.target.value);
        }}
        required
      />
      <ErrorText error={save.error} conflict={t('chat.labels.taken')} />
      {label && (
        <DangerPanel
          actions={[
            {
              title: t('chat.labels.delete', { name: label.name }),
              body: t('chat.labels.deleteBody'),
              onClick: () => {
                setConfirming(true);
              },
            },
          ]}
        >
          {confirming && (
            <ConfirmDialog
              open
              tone="danger"
              title={t('chat.labels.delete', { name: label.name })}
              body={t('chat.labels.deleteBody')}
              confirmLabel={t('chat.labels.deleteAction')}
              cancelLabel={t('chat.message.cancel')}
              busy={remove.isPending}
              {...(remove.error ? { error: t('ui.error.unknown') } : {})}
              onConfirm={() => {
                remove.mutate(label.id, { onSuccess: onClose });
              }}
              onClose={() => {
                setConfirming(false);
              }}
            />
          )}
        </DangerPanel>
      )}
    </FormDialog>
  );
}
