// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Select } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import type { FieldProps } from '../context';

/** A target the definition names, chosen by its name. One that is not
 * offered (any more) stays chosen as `unknown`; `none` says that nothing
 * is offered. */
export function NamedField({
  field: { id, field, value, set, text },
  offered,
  unknown,
  none = '',
}: {
  field: FieldProps;
  /** What can be chosen, undefined until it is read. */
  offered: { id: string; name: string }[] | undefined;
  unknown: string;
  none?: string;
}) {
  const { t } = useTranslation();
  const current = typeof value === 'string' ? value : '';
  const known = offered?.some((o) => o.id === current);
  return (
    <Select
      id={id}
      {...text}
      hint={text.hint || (offered?.length === 0 ? none : '')}
      required={field.required}
      value={current}
      onChange={(e) => {
        set(e.target.value);
      }}
    >
      <option value="">{t('workflows.editor.choose')}</option>
      {current !== '' && !known && <option value={current}>{unknown}</option>}
      {offered?.map((o) => (
        <option key={o.id} value={o.id}>
          {o.name}
        </option>
      ))}
    </Select>
  );
}
