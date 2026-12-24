// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Select } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { type FieldProps, useEditing } from './context';
import { useStartable } from './queries';

/** A workflow another one starts, by name: one whose trigger is a
 * command, where this one runs, and never itself. */
export function WorkflowField({ id, field, value, set, text }: FieldProps) {
  const { t } = useTranslation();
  const { home } = useEditing();
  const startable = useStartable(home);
  const current = typeof value === 'string' ? value : '';
  const offered = (startable.data ?? []).filter((w) => w.id !== home.workflowId);
  const known = offered.some((w) => w.id === current);
  return (
    <Select
      id={id}
      {...text}
      hint={
        text.hint ||
        (startable.isSuccess && offered.length === 0 ? t('workflows.editor.noStartable') : '')
      }
      required={field.required}
      value={current}
      onChange={(e) => {
        set(e.target.value);
      }}
    >
      <option value="">{t('workflows.editor.choose')}</option>
      {current !== '' && !known && (
        <option value={current}>{t('workflows.editor.unknownWorkflow')}</option>
      )}
      {offered.map((w) => (
        <option key={w.id} value={w.id}>
          {w.name}
        </option>
      ))}
    </Select>
  );
}
