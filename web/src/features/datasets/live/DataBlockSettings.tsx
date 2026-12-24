// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Checkbox, Select } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { FormDialog } from '../../../ui/page/dialogs';
import type { LiveBlockParams } from '../../slots';
import { type DataSet, type DataSetColumn, useDataSet, useDataSets } from '../queries';
import { NewDataSetDialog } from '../settings';
import { useAudienceText } from '../useAudienceText';
import { type Shape, shapes } from '../shown';
import { type DataParams, isDataParams } from './params';

/** Asks which data set of the conversation a block shows, and how. One
 * that is missing is created on the way. */
export function DataBlockSettings({
  channelId,
  params,
  onDone,
  onClose,
}: {
  channelId: string;
  params: LiveBlockParams | undefined;
  onDone: (params: LiveBlockParams) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const [chosen, setChosen] = useState<DataParams>(
    params && isDataParams(params) ? params : { dataSetId: '', as: 'table' },
  );
  const [creating, setCreating] = useState(false);
  const dataSet = useDataSet(chosen.dataSetId, chosen.dataSetId !== '').data;
  const pick = (dataSetId: string) => {
    setChosen({ dataSetId, as: chosen.as });
  };
  if (creating) {
    return (
      <NewDataSetDialog
        channelId={channelId}
        onDone={(made) => {
          pick(made.id);
        }}
        onClose={() => {
          setCreating(false);
        }}
      />
    );
  }
  return (
    <FormDialog
      title={t('dataSets.one')}
      pending={false}
      submitLabel={t(params ? 'ui.save' : 'dataSets.block.insert')}
      canSubmit={chosen.dataSetId !== ''}
      onSubmit={() => {
        onDone({ ...chosen });
      }}
      onClose={onClose}
    >
      <DataSetChoice
        id={`${id}-set`}
        channelId={channelId}
        dataSet={dataSet}
        value={chosen.dataSetId}
        onChange={pick}
      />
      <div>
        <Button
          type="button"
          variant="secondary"
          size="sm"
          onClick={() => {
            setCreating(true);
          }}
        >
          {t('dataSets.new')}
        </Button>
      </div>
      <ShapeFields id={id} columns={dataSet?.columns ?? []} chosen={chosen} onChange={setChosen} />
    </FormDialog>
  );
}

function DataSetChoice({
  id,
  channelId,
  dataSet,
  value,
  onChange,
}: {
  id: string;
  channelId: string;
  dataSet: DataSet | undefined;
  value: string;
  onChange: (id: string) => void;
}) {
  const { t } = useTranslation();
  const sees = useAudienceText();
  const list = useDataSets(channelId);
  const offered = (list.data?.pages.flatMap((p) => p.items) ?? []).filter(
    (d) => d.state !== 'restricted',
  );
  const known = offered.some((d) => d.id === value);
  return (
    <>
      <Select
        id={id}
        label={t('dataSets.one')}
        {...(dataSet?.audience && { hint: sees(dataSet) })}
        required
        value={value}
        onChange={(e) => {
          onChange(e.target.value);
        }}
      >
        <option value="">{t('dataSets.block.choose')}</option>
        {value !== '' && !known && (
          <option value={value}>{dataSet?.name ?? t('dataSets.view.restricted')}</option>
        )}
        {offered.map((d) => (
          <option key={d.id} value={d.id}>
            {d.name}
          </option>
        ))}
      </Select>
      {list.hasNextPage && (
        <div>
          <Button
            type="button"
            variant="secondary"
            size="sm"
            loading={list.isFetchingNextPage}
            onClick={() => void list.fetchNextPage()}
          >
            {t('dataSets.block.more')}
          </Button>
        </div>
      )}
      <ErrorText error={list.error} />
    </>
  );
}

/** The shape, and which columns it draws along which. */
function ShapeFields({
  id,
  columns,
  chosen,
  onChange,
}: {
  id: string;
  columns: readonly DataSetColumn[];
  chosen: DataParams;
  onChange: (next: DataParams) => void;
}) {
  const { t } = useTranslation();
  const { dataSetId, as } = chosen;
  const drawn = columns.filter((c) => as === 'table' || c.type === 'number');
  const put = (names: string[]) => {
    const next: DataParams = { ...chosen, columns: names };
    if (names.length === 0) delete next.columns;
    onChange(next);
  };
  return (
    <>
      <Select
        id={`${id}-as`}
        label={t('dataSets.block.as')}
        value={as}
        onChange={(e) => {
          onChange({ dataSetId, as: e.target.value as Shape });
        }}
      >
        {shapes.map((s) => (
          <option key={s} value={s}>
            {t(`dataSets.block.shape.${s}`)}
          </option>
        ))}
      </Select>
      {as === 'number' && drawn.length > 0 && (
        <Select
          id={`${id}-column`}
          label={t('dataSets.block.column')}
          value={chosen.columns?.[0] ?? drawn[0]?.name}
          onChange={(e) => {
            put([e.target.value]);
          }}
        >
          {drawn.map((c) => (
            <option key={c.name} value={c.name}>
              {c.name}
            </option>
          ))}
        </Select>
      )}
      {as !== 'number' && drawn.length > 0 && (
        <fieldset>
          <legend>{t('dataSets.columns')}</legend>
          <p className="hint">{t('dataSets.block.columnsHint')}</p>
          {drawn.map(({ name }) => (
            <Checkbox
              key={name}
              id={`${id}-column-${name}`}
              label={name}
              checked={chosen.columns?.includes(name) ?? false}
              onChange={(e) => {
                const others = (chosen.columns ?? []).filter((n) => n !== name);
                put(e.target.checked ? [...others, name] : others);
              }}
            />
          ))}
        </fieldset>
      )}
      {(as === 'line' || as === 'bar') && (
        <AxisField id={`${id}-axis`} columns={columns} chosen={chosen} onChange={onChange} />
      )}
    </>
  );
}

/** What a chart runs along: a text or time column, else when the rows were
 * written. */
function AxisField({
  id,
  columns,
  chosen,
  onChange,
}: {
  id: string;
  columns: readonly DataSetColumn[];
  chosen: DataParams;
  onChange: (next: DataParams) => void;
}) {
  const { t } = useTranslation();
  const along = columns.filter((c) => c.type !== 'number');
  if (along.length === 0) return null;
  return (
    <Select
      id={id}
      label={t('dataSets.block.axis')}
      value={chosen.axis ?? ''}
      onChange={(e) => {
        const next: DataParams = { ...chosen, axis: e.target.value };
        if (next.axis === '') delete next.axis;
        onChange(next);
      }}
    >
      <option value="">{t('dataSets.block.axisWritten')}</option>
      {along.map((c) => (
        <option key={c.name} value={c.name}>
          {c.name}
        </option>
      ))}
    </Select>
  );
}
