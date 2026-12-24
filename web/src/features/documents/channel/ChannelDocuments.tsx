// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, EmptyState, Loading, RecordDetail, Stack, Toolbar } from '@data-insights-ai/ui';
import { useNavigate } from '@tanstack/react-router';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { RecordRow } from '../../../ui/lists/collection';
import type { Channel } from '../../chat';
import { useOffersChannelDocument, useOpenChannelDocument } from './channelDocument';
import { documentLink } from './documentLink';
import { NewDocument } from './NewDocument';
import { useDocuments } from '../queries';
import { useEdited } from './useEdited';
import { useMayCreateDocuments } from './useMayCreateDocuments';

/** A conversation's documents, the newest first, in its details; whoever
 * writes there adds one, as far as the workspace lets them. */
export function ChannelDocumentsTab({ channel }: { channel: Channel }) {
  const { t } = useTranslation();
  const edited = useEdited();
  const navigate = useNavigate();
  const list = useDocuments(channel.id);
  const writes = channel.mayPost === true && !channel.archived;
  const mayCreate = useMayCreateDocuments(channel) === true && writes;
  const invitation = mayCreate ? { body: t('documents.noneBody') } : {};
  const items = list.data?.pages.flatMap((p) => p.items) ?? [];
  return (
    <Stack gap={16}>
      <p>{t('documents.intro')}</p>
      {writes && <Adding channel={channel} mayCreate={mayCreate} />}
      <ErrorText error={list.error} />
      {list.isPending && <Loading label={t('ui.loading')} />}
      {list.isSuccess && items.length === 0 && (
        <EmptyState {...invitation} title={t('documents.none')} />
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
            <RecordDetail>
              {[...(d.channelDocument ? [t('documents.channel.name')] : []), edited(d)].join(' · ')}
            </RecordDetail>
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
    </Stack>
  );
}

/** What who writes in the conversation starts here: a new document where the
 * workspace lets them create one, and the channel document. */
function Adding({ channel, mayCreate }: { channel: Channel; mayCreate: boolean }) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [adding, setAdding] = useState(false);
  const open = useOpenChannelDocument(channel.id);
  const opens = useOffersChannelDocument(channel);
  if (!mayCreate && !opens) return null;
  return (
    <>
      <Toolbar>
        {mayCreate && (
          <Button
            onClick={() => {
              setAdding(true);
            }}
          >
            {t('documents.new')}
          </Button>
        )}
        {opens && (
          <Button
            variant="secondary"
            loading={open.isPending}
            onClick={() => {
              open.mutate(undefined, {
                onSuccess: (d) => {
                  void navigate(documentLink(d));
                },
              });
            }}
          >
            {t('documents.channel.name')}
          </Button>
        )}
      </Toolbar>
      <ErrorText error={open.error} />
      {adding && (
        <NewDocument
          channelId={channel.id}
          onClose={() => {
            setAdding(false);
          }}
        />
      )}
    </>
  );
}
