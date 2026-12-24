// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import { type FieldProps, useEditing } from '../context';
import { NamedField } from './NamedField';
import { useStartable } from '../queries';

/** A workflow another one starts, by name: one whose trigger is a
 * command, where this one runs, and never itself. */
export function WorkflowField(props: FieldProps) {
  const { t } = useTranslation();
  const { home } = useEditing();
  const startable = useStartable(home);
  return (
    <NamedField
      field={props}
      offered={startable.data?.filter((w) => w.id !== home.workflowId)}
      unknown={t('workflows.editor.unknownWorkflow')}
      none={t('workflows.editor.noStartable')}
    />
  );
}
