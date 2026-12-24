// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Select, Stack } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ChannelField } from '../../assistant';
import { type DataSet, useAudienceText, useDataSet, useDataSets } from '../../datasets';
import { type FieldProps, useEditing } from './context';
import { at } from './draft';
import { FieldGroup } from './ListFields';
import { ReferenceText } from './TextValue';

/** Those a workflow can write to: one of the setting own keeps no rows. */
const fillable = (pages: readonly { items: DataSet[] }[] = []) =>
  pages.flatMap((p) => p.items).filter((d) => d.state === 'ready' && d.audience !== 'own');

/**
 * The data set a step fills: its channel, the workflow's own at first, and
 * one of that channel's. Under it stands who will see what the step
 * writes, before the workflow is saved: it was read with one person's or
 * the admins' connection.
 */
export function DataSetField({ id, field, value, set, text }: FieldProps) {
  const { t } = useTranslation();
  const editing = useEditing();
  const sees = useAudienceText();
  const current = typeof value === 'string' ? value : '';
  const chosen = useDataSet(current, current !== '').data;
  const [picked, setPicked] = useState<string>();
  const channelId = picked ?? chosen?.channelId ?? editing.channelId ?? '';
  const list = useDataSets(channelId, channelId !== '');
  const offered = fillable(list.data?.pages);
  const known = offered.some((d) => d.id === current);
  const seen = chosen?.audience && sees(chosen);
  return (
    <Stack gap={8}>
      <ChannelField
        id={`${id}-channel`}
        label={t('workflows.editor.channelOf', { name: text.label })}
        value={channelId}
        onChange={(next) => {
          setPicked(next);
          if (next !== channelId) set(undefined);
        }}
      />
      <Select
        id={id}
        {...text}
        hint={text.hintTone === 'error' ? text.hint : (seen ?? text.hint)}
        required={field.required}
        value={current}
        onChange={(e) => {
          set(e.target.value);
        }}
      >
        <option value="">{t('workflows.editor.choose')}</option>
        {current !== '' && !known && (
          <option value={current}>{chosen?.name ?? t('workflows.editor.unknownDataSet')}</option>
        )}
        {offered.map((d) => (
          <option key={d.id} value={d.id}>
            {d.name}
          </option>
        ))}
      </Select>
    </Stack>
  );
}

const cellsOf = (v: unknown): Record<string, string> =>
  v !== null && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, string>) : {};

/** A value for each column of the step's data set. One set for a column
 * the data set does not have stays shown until it is removed. */
export function CellsField(props: FieldProps) {
  const { id, field, path, value, set, text } = props;
  const { t } = useTranslation();
  const { definition } = useEditing();
  const dataSet = at(definition, [...path.slice(0, -1), 'dataSet']);
  const dataSetId = typeof dataSet === 'string' ? dataSet : '';
  const columns = useDataSet(dataSetId, dataSetId !== '').data?.columns?.map((c) => c.name) ?? [];
  const cells = cellsOf(value);
  const put = (name: string, v: unknown) => {
    const next = Object.entries(cells).filter(([n]) => n !== name);
    if (typeof v === 'string' && v !== '') next.push([name, v]);
    set(next.length === 0 ? undefined : Object.fromEntries(next));
  };
  const gone = Object.keys(cells).filter((name) => !columns.includes(name));
  return (
    <FieldGroup id={id} field={field} text={text} gap={8}>
      {[...columns, ...gone].map((name) => (
        <div key={name} className="workflow-editor-row">
          <ReferenceText
            {...props}
            id={`${id}-${name}`}
            field={{ ...field, required: false }}
            text={{ label: name, hint: '', hintTone: text.hintTone }}
            value={cells[name]}
            set={(v) => {
              put(name, v);
            }}
          />
          {gone.includes(name) && (
            <Button
              variant="ghost"
              aria-label={t('workflows.editor.removeItem', { name })}
              onClick={() => {
                put(name, undefined);
              }}
            >
              {t('workflows.editor.remove')}
            </Button>
          )}
        </div>
      ))}
    </FieldGroup>
  );
}
