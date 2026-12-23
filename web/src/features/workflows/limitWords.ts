// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import { regional } from '../../i18n/regional';
import { formatSize } from '../files';
import type { WorkflowLimitName } from './limitBounds';

/** A limit's name and value as facts read: the data of a run as a size,
 * "1 MB", and not in the bytes its field takes. */
export function useLimitWords() {
  const { t, i18n } = useTranslation();
  return {
    nameOf: (name: WorkflowLimitName) =>
      t(name === 'dataPerRun' ? 'workflows.limits.dataPerRunSize' : `workflows.limits.${name}`),
    valueOf: (name: WorkflowLimitName, value: number) =>
      name === 'dataPerRun' ? formatSize(value, t, regional(i18n.language)) : String(value),
  };
}
