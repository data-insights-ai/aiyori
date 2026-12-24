// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Select, Stack, TextField, Toolbar } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import type { DataSetColumn } from '../queries';
import { columnFits } from './draft';
import './settings.css';

const types = ['text', 'number', 'time'] as const;
const maxColumns = 20;

/** The columns, a row each with its name and type. Those `fixed` hold rows
 * and stay as they are; more can be added. */
export function ColumnsField({
  id,
  columns,
  fixed,
  onChange,
}: {
  id: string;
  columns: DataSetColumn[];
  /** How many of the first columns stay. */
  fixed: number;
  onChange: (columns: DataSetColumn[]) => void;
}) {
  const { t } = useTranslation();
  const put = (i: number, c: DataSetColumn) => {
    onChange(columns.map((x, j) => (j === i ? c : x)));
  };
  return (
    <fieldset className="data-set-fields">
      <legend>{t('dataSets.columns')}</legend>
      <Stack gap={8}>
        {columns.map((c, i) => {
          const wrong = c.name !== '' && !columnFits(columns, i);
          return (
            <div key={i} className="data-set-column">
              <TextField
                id={`${id}-${String(i)}-name`}
                label={t('dataSets.columnName', { n: i + 1 })}
                mono
                required
                maxLength={64}
                disabled={i < fixed}
                value={c.name}
                {...(wrong && { hint: t('dataSets.columnHint'), hintTone: 'error' as const })}
                onChange={(e) => {
                  put(i, { ...c, name: e.target.value });
                }}
              />
              <Select
                id={`${id}-${String(i)}-type`}
                label={t('dataSets.columnType', { n: i + 1 })}
                disabled={i < fixed}
                value={c.type}
                onChange={(e) => {
                  put(i, { ...c, type: e.target.value as DataSetColumn['type'] });
                }}
              >
                {types.map((type) => (
                  <option key={type} value={type}>
                    {t(`dataSets.type.${type}`)}
                  </option>
                ))}
              </Select>
              {i >= fixed && columns.length > 1 && (
                <Button
                  variant="ghost"
                  aria-label={t('dataSets.removeColumn', { name: c.name || String(i + 1) })}
                  onClick={() => {
                    onChange(columns.filter((_, j) => j !== i));
                  }}
                >
                  {t('ui.remove')}
                </Button>
              )}
            </div>
          );
        })}
        <Toolbar>
          <Button
            variant="secondary"
            size="sm"
            disabled={columns.length >= maxColumns}
            onClick={() => {
              onChange([...columns, { name: '', type: 'text' }]);
            }}
          >
            {t('dataSets.addColumn')}
          </Button>
        </Toolbar>
      </Stack>
    </fieldset>
  );
}
