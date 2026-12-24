// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Notice, NoticeTitle, Select, TextField } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { FormDialog } from '../../../ui/page/dialogs';
import { type DataSet, useCreateDataSet, useUpdateDataSet } from '../queries';
import { AudienceField } from './AudienceField';
import { ColumnsField } from './ColumnsField';
import { changeOf, complete, type Draft, draftOf, effectOn, emptyDraft, newOf } from './draft';

/** Creates a data set in a conversation; onDone gets it. */
export function NewDataSetDialog({
  channelId,
  onDone,
  onClose,
}: {
  channelId: string;
  onDone?: (made: DataSet) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const create = useCreateDataSet(channelId);
  return (
    <DataSetForm
      title={t('dataSets.new')}
      submitLabel={t('dataSets.create')}
      save={create}
      conflict={t('dataSets.full')}
      onSubmit={(draft) => {
        create.mutate(newOf(draft), {
          onSuccess: (made) => {
            onDone?.(made);
            onClose();
          },
        });
      }}
      onClose={onClose}
    />
  );
}

/** Changes a data set's name, columns and who sees it. */
export function EditDataSetDialog({ dataSet, onClose }: { dataSet: DataSet; onClose: () => void }) {
  const { t } = useTranslation();
  const update = useUpdateDataSet(dataSet.id);
  // The version the person saw: a change of someone else's meanwhile is
  // refused, never overwritten.
  const [stored] = useState(dataSet);
  return (
    <DataSetForm
      title={t('dataSets.edit')}
      submitLabel={t('ui.save')}
      save={update}
      conflict={t('dataSets.conflict')}
      stored={stored}
      onSubmit={(draft) => {
        update.mutate(changeOf(draft, stored), { onSuccess: onClose });
      }}
      onClose={onClose}
    />
  );
}

/** The form of both, in a portal: a document's editor and the composer
 * may open it, and forms do not nest. */
function DataSetForm({
  title,
  submitLabel,
  save,
  conflict,
  stored,
  onSubmit,
  onClose,
}: {
  title: string;
  submitLabel: string;
  save: { isPending: boolean; error: Error | null };
  conflict: string;
  stored?: DataSet;
  onSubmit: (draft: Draft) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const [draft, setDraft] = useState(() => (stored ? draftOf(stored) : emptyDraft));
  const set = (change: Partial<Draft>) => {
    setDraft((d) => ({ ...d, ...change }));
  };
  const hidden = stored?.state === 'restricted';
  const effect = stored && effectOn(draft, stored);
  return createPortal(
    <FormDialog
      title={title}
      submitLabel={submitLabel}
      pending={save.isPending}
      canSubmit={complete(draft, hidden)}
      onSubmit={() => {
        onSubmit(draft);
      }}
      onClose={onClose}
    >
      {hidden ? (
        <p className="hint">{t('dataSets.hiddenFromYou')}</p>
      ) : (
        <TableFields
          draft={draft}
          set={set}
          written={(stored?.rowCount ?? 0) > 0}
          stored={stored}
        />
      )}
      <AudienceField draft={draft} set={set} />
      {effect && (
        <Notice variant="line" tone="warn">
          <NoticeTitle>{t(`dataSets.effect.${effect}`)}</NoticeTitle>
        </Notice>
      )}
      <ErrorText error={save.error} conflict={conflict} invalid={t('dataSets.invalid')} />
    </FormDialog>,
    document.body,
  );
}

/** The name, the columns and the key. While there are rows the key and
 * their columns stay. */
function TableFields({
  draft,
  set,
  written,
  stored,
}: {
  draft: Draft;
  set: (change: Partial<Draft>) => void;
  written: boolean;
  stored: DataSet | undefined;
}) {
  const { t } = useTranslation();
  const id = useId();
  return (
    <>
      <TextField
        id={`${id}-name`}
        label={t('dataSets.name')}
        required
        maxLength={80}
        value={draft.name}
        onChange={(e) => {
          set({ name: e.target.value });
        }}
      />
      <ColumnsField
        id={`${id}-columns`}
        columns={draft.columns}
        fixed={written ? (stored?.columns?.length ?? 0) : 0}
        onChange={(columns) => {
          const kept = columns.some((c) => c.name === draft.keyColumn);
          set({ columns, ...(!kept && { keyColumn: '' }) });
        }}
      />
      {draft.audience !== 'own' && (
        <Select
          id={`${id}-key`}
          label={t('dataSets.key')}
          hint={t(written ? 'dataSets.keyFixed' : 'dataSets.keyHint')}
          disabled={written}
          value={draft.keyColumn}
          onChange={(e) => {
            set({ keyColumn: e.target.value });
          }}
        >
          <option value="">{t('dataSets.noKey')}</option>
          {draft.columns
            .filter((c) => c.name !== '')
            .map((c, i) => (
              <option key={i} value={c.name}>
                {c.name}
              </option>
            ))}
        </Select>
      )}
    </>
  );
}
