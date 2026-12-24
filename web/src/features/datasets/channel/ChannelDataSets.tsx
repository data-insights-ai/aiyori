// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, EmptyState, Loading, RecordDetail, Stack } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { RecordRow } from '../../../ui/lists/collection';
import type { Channel } from '../../chat';
import { useDateTime } from '../../people/preferences';
import { type DataSet, useDataSets } from '../queries';
import { NewDataSetDialog } from '../settings/DataSetDialog';
import { DataSetPanel } from './DataSetPanel';

/** A conversation's data sets, the newest first, in its details; whoever
 * writes there adds one. One restricted to others is not listed, except
 * for who manages it, without its name. */
export function ChannelDataSetsTab({ channel }: { channel: Channel }) {
  const { t } = useTranslation();
  const [adding, setAdding] = useState(false);
  const [opened, setOpened] = useState<string>();
  const list = useDataSets(channel.id);
  const items = list.data?.pages.flatMap((p) => p.items) ?? [];
  return (
    <Stack gap={16}>
      <p>{t('dataSets.intro')}</p>
      {channel.mayPost === true && !channel.archived && (
        <div>
          <Button
            onClick={() => {
              setAdding(true);
            }}
          >
            {t('dataSets.new')}
          </Button>
        </div>
      )}
      <ErrorText error={list.error} />
      {list.isPending && <Loading label={t('ui.loading')} />}
      {list.isSuccess && items.length === 0 && (
        <EmptyState title={t('dataSets.none')} body={t('dataSets.noneBody')} />
      )}
      <div>
        {items.map((d) => (
          <RecordRow
            key={d.id}
            title={d.name ?? t('dataSets.restricted')}
            onOpen={() => {
              setOpened(d.id);
            }}
          >
            <RowDetail dataSet={d} />
          </RecordRow>
        ))}
      </div>
      {list.hasNextPage && (
        <Button
          variant="secondary"
          loading={list.isFetchingNextPage}
          onClick={() => void list.fetchNextPage()}
        >
          {t('dataSets.more')}
        </Button>
      )}
      {adding && (
        <NewDataSetDialog
          channelId={channel.id}
          onClose={() => {
            setAdding(false);
          }}
        />
      )}
      {opened && (
        <DataSetPanel
          dataSetId={opened}
          onClose={() => {
            setOpened(undefined);
          }}
        />
      )}
    </Stack>
  );
}

function RowDetail({ dataSet: d }: { dataSet: DataSet }) {
  const { t } = useTranslation();
  const when = useDateTime();
  const parts = [
    d.audience && t(`dataSets.audienceMode.${d.audience}`),
    d.writtenAt && t('dataSets.view.written', { at: when(d.writtenAt) }),
    d.failure && t('dataSets.lastFailed'),
  ];
  return <RecordDetail>{parts.filter(Boolean).join(' · ')}</RecordDetail>;
}
