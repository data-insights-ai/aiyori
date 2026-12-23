// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, EmptyState, Loading, RecordDetail, Stack } from '@data-insights-ai/ui';
import { useNavigate } from '@tanstack/react-router';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { RecordRow } from '../../../ui/lists/collection';
import type { Channel } from '../../chat';
import { documentLink } from './documentLink';
import { NewDocument } from './NewDocument';
import { useDocuments } from '../queries';
import { useEdited } from './useEdited';

/** A conversation's documents, the newest first, in its details; whoever
 * writes there adds one. */
export function ChannelDocumentsTab({ channel }: { channel: Channel }) {
  const { t } = useTranslation();
  const edited = useEdited();
  const navigate = useNavigate();
  const [adding, setAdding] = useState(false);
  const list = useDocuments(channel.id);
  const items = list.data?.pages.flatMap((p) => p.items) ?? [];
  return (
    <Stack gap={16}>
      <p>{t('documents.intro')}</p>
      {channel.mayPost === true && !channel.archived && (
        <div>
          <Button
            onClick={() => {
              setAdding(true);
            }}
          >
            {t('documents.new')}
          </Button>
        </div>
      )}
      <ErrorText error={list.error} />
      {list.isPending && <Loading label={t('ui.loading')} />}
      {list.isSuccess && items.length === 0 && (
        <EmptyState title={t('documents.none')} body={t('documents.noneBody')} />
      )}
      <div>
        {items.map((d) => (
          <RecordRow
            key={d.id}
            title={d.title}
            onOpen={() => {
              void navigate(documentLink(d));
            }}
          >
            <RecordDetail>{edited(d)}</RecordDetail>
          </RecordRow>
        ))}
      </div>
      {list.hasNextPage && (
        <Button
          variant="secondary"
          loading={list.isFetchingNextPage}
          onClick={() => void list.fetchNextPage()}
        >
          {t('documents.more')}
        </Button>
      )}
      {adding && (
        <NewDocument
          channelId={channel.id}
          onClose={() => {
            setAdding(false);
          }}
        />
      )}
    </Stack>
  );
}
