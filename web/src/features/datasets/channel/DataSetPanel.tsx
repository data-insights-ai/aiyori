// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Loading, Stack } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { ConfirmedRemoval, SideDialog } from '../../../ui/page/dialogs';
import { isMissing } from '../../../ui/page/missing';
import { useMe } from '../../identity';
import { type DataSet, useDataSet, useDeleteDataSet } from '../queries';
import { EditDataSetDialog } from '../settings/DataSetDialog';
import { useAudienceText } from '../settings/useAudienceText';
import { DataSetView } from '../view/DataSetView';
import { Fillers } from './Fillers';

/** A data set opened from its conversation's list: its rows, who sees
 * them, the workflows that fill it and what its managers change. */
export function DataSetPanel({ dataSetId, onClose }: { dataSetId: string; onClose: () => void }) {
  const { t } = useTranslation();
  const one = useDataSet(dataSetId);
  const [editing, setEditing] = useState(false);
  const d = one.data;
  if (d && editing) {
    return (
      <EditDataSetDialog
        dataSet={d}
        onClose={() => {
          setEditing(false);
        }}
      />
    );
  }
  return (
    <SideDialog
      size="lg"
      eyebrow={t('dataSets.kind')}
      title={d?.name ?? t('dataSets.restricted')}
      onClose={onClose}
    >
      <Stack gap={16}>
        {one.isPending && <Loading label={t('ui.loading')} />}
        {!isMissing(one.error) && <ErrorText error={one.error} />}
        {(d ?? isMissing(one.error)) && <DataSetView dataSetId={dataSetId} />}
        {d && (
          <Settings
            dataSet={d}
            onEdit={() => {
              setEditing(true);
            }}
            onDeleted={onClose}
          />
        )}
      </Stack>
    </SideDialog>
  );
}

function Settings({
  dataSet,
  onEdit,
  onDeleted,
}: {
  dataSet: DataSet;
  onEdit: () => void;
  onDeleted: () => void;
}) {
  const { t } = useTranslation();
  const admin = useMe().data?.role === 'admin';
  const sees = useAudienceText();
  const remove = useDeleteDataSet(dataSet);
  return (
    <>
      {dataSet.audience && <p>{sees(dataSet)}</p>}
      <Fillers dataSet={dataSet} />
      {dataSet.canManage && (
        <div>
          <Button variant="secondary" onClick={onEdit}>
            {t('ui.edit')}
          </Button>
        </div>
      )}
      {(dataSet.canManage || admin) && (
        <ConfirmedRemoval
          title={t('dataSets.delete')}
          body={t('dataSets.deleteBody')}
          confirmLabel={t('ui.delete')}
          pending={remove.isPending}
          error={<ErrorText error={remove.error} />}
          remove={(close) => {
            remove.mutate(undefined, { onSuccess: onDeleted, onSettled: close });
          }}
        />
      )}
    </>
  );
}
