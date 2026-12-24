// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import type { Workflow } from './queries';

/** A workflow's name; a built-in one's in the reader's language. */
export function useWorkflowName() {
  const { t } = useTranslation();
  return (w: Pick<Workflow, 'name' | 'builtIn'>) =>
    w.builtIn ? t(`workflows.${w.builtIn}.name`) : w.name;
}
