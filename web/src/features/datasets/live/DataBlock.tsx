// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useEffect } from 'react';
import { useTranslation } from 'react-i18next';

import { isMissing } from '../../../ui/page/missing';
import type { LiveBlockData } from '../../slots';
import { useDataSet } from '../queries';
import { columnsShown } from '../shown';
import { DataSetView } from '../view';
import { type DataParams, isDataParams } from './params';

/** The live block `data`: a data set as each reader may see it. */
export function DataBlock({ params, ...block }: LiveBlockData) {
  return isDataParams(params) ? <DataSetBlock params={params} {...block} /> : null;
}

function DataSetBlock({
  params,
  channelId,
  onTitle,
}: Omit<LiveBlockData, 'params'> & { params: DataParams }) {
  const { dataSetId, ...shown } = params;
  const title = useTitle(params);
  useEffect(() => {
    onTitle(title);
    return () => {
      onTitle(undefined);
    };
  }, [onTitle, title]);
  return <DataSetView dataSetId={dataSetId} shown={shown} documentIn={channelId} />;
}

/** The data set's name, with the column where the block shows only one;
 * none for who may not know it. */
function useTitle(params: DataParams) {
  const { t } = useTranslation();
  const { data, error } = useDataSet(params.dataSetId);
  if (!data?.name || isMissing(error)) return undefined;
  const [column, ...more] = columnsShown(data.columns ?? [], params);
  if (!column || more.length > 0) return data.name;
  return t('dataSets.block.title', { name: data.name, column: column.name });
}
