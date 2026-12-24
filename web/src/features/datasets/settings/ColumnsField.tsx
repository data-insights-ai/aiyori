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
  return (
    <fieldset className="data-set-fields">
      <legend>{t('dataSets.columns')}</legend>
      <Stack gap={8}>
        {columns.map((c, i) => (
          <ColumnRow
            key={i}
            id={`${id}-${String(i)}`}
            n={i + 1}
            column={c}
            wrong={c.name !== '' && !columnFits(columns, i)}
            fixed={i < fixed}
            onChange={(next) => {
              onChange(columns.map((x, j) => (j === i ? next : x)));
            }}
            {...(i >= fixed &&
              columns.length > 1 && {
                onRemove: () => {
                  onChange(columns.filter((_, j) => j !== i));
                },
              })}
          />
        ))}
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

function ColumnRow({
  id,
  n,
  column,
  wrong,
  fixed,
  onChange,
  onRemove,
}: {
  id: string;
  /** Its place, from 1. */
  n: number;
  column: DataSetColumn;
  /** Its name is no name of a column, or another's. */
  wrong: boolean;
  fixed: boolean;
  onChange: (next: DataSetColumn) => void;
  onRemove?: () => void;
}) {
  const { t } = useTranslation();
  return (
    <div className="data-set-column">
      <TextField
        id={`${id}-name`}
        label={t('dataSets.columnName', { n })}
        mono
        required
        maxLength={64}
        disabled={fixed}
        value={column.name}
        {...(wrong && { hint: t('dataSets.columnHint'), hintTone: 'error' as const })}
        onChange={(e) => {
          onChange({ ...column, name: e.target.value });
        }}
      />
      <Select
        id={`${id}-type`}
        label={t('dataSets.columnType', { n })}
        disabled={fixed}
        value={column.type}
        onChange={(e) => {
          onChange({ ...column, type: e.target.value as DataSetColumn['type'] });
        }}
      >
        {types.map((type) => (
          <option key={type} value={type}>
            {t(`dataSets.type.${type}`)}
          </option>
        ))}
      </Select>
      {onRemove && (
        <Button
          variant="ghost"
          aria-label={t('dataSets.removeColumn', { name: column.name || String(n) })}
          onClick={onRemove}
        >
          {t('ui.remove')}
        </Button>
      )}
    </div>
  );
}
