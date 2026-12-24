// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { isId, type LiveBlockParams, only } from '../../slots';
import { type Shape, shapes, type Shown } from '../shown';

/** What a document keeps of a data set's live block: which one and how it
 * shows, never its name or a row. */
export interface DataParams extends Shown {
  dataSetId: string;
}

const column = /^[A-Za-z0-9_-]{1,64}$/;
const isColumn = (v: unknown) => typeof v === 'string' && column.test(v);

/** Whether the server's schema of the block (live.go) takes them too. */
export function isDataParams(p: LiveBlockParams): p is LiveBlockParams & DataParams {
  const { dataSetId, as, columns, axis } = p;
  const list = columns ?? [];
  return (
    only(p, ['dataSetId', 'as', 'columns', 'axis']) &&
    isId(dataSetId) &&
    shapes.includes(as as Shape) &&
    Array.isArray(list) &&
    list.length <= 20 &&
    list.every(isColumn) &&
    (axis === undefined || isColumn(axis))
  );
}
