// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { LiveBlockParams } from '../../slots';
import { DataSetView } from '../view';
import { isDataParams } from './params';

/** The live block `data`: a data set as each reader may see it. */
export function DataBlock({ params, channelId }: { params: LiveBlockParams; channelId: string }) {
  if (!isDataParams(params)) return null;
  const { dataSetId, ...shown } = params;
  return <DataSetView dataSetId={dataSetId} shown={shown} documentIn={channelId} />;
}
