// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, EmptyState, Loading, Stack, Toolbar } from '@data-insights-ai/ui';
import { useNavigate } from '@tanstack/react-router';
import { lazy, Suspense, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import type { Channel } from '../../chat';
import { hasChannelDocument, useOpenChannelDocument } from './channelDocument';
import { documentLink } from './documentLink';
import { NewDocument } from './NewDocument';
import { isSealed, useDocuments } from '../queries';
import { DocumentRow } from './DocumentRow';

const SealedRow = lazy(() => import('./sealedShown').then((m) => ({ default: m.SealedRow })));

/** A conversation's documents, the newest first, in its details; whoever
 * writes there adds one. */
export function ChannelDocumentsTab({ channel }: { channel: Channel }) {
  const { t } = useTranslation();
  const [adding, setAdding] = useState(false);
  const list = useDocuments(channel.id);
  // What the server could read is none of an encrypted conversation's.
  const items = (list.data?.pages.flatMap((p) => p.items) ?? []).filter(
    (d) => !channel.encrypted || isSealed(d),
  );
  const open = useOpenChannelDocument(channel.id);
  const navigate = useNavigate();
  return (
    <Stack gap={16}>
      <p>{t('documents.intro')}</p>
      {channel.mayPost === true && !channel.archived && (
        <Toolbar>
          <Button
            onClick={() => {
              setAdding(true);
            }}
          >
            {t('documents.new')}
          </Button>
          {hasChannelDocument(channel) && (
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
      )}
      <ErrorText error={open.error} />
      <ErrorText error={list.error} />
      {list.isPending && <Loading label={t('ui.loading')} />}
      {list.isSuccess && items.length === 0 && (
        <EmptyState title={t('documents.none')} body={t('documents.noneBody')} />
      )}
      <div>
        {items.map((d) =>
          isSealed(d) ? (
            <Suspense key={d.id} fallback={null}>
              <SealedRow document={d} />
            </Suspense>
          ) : (
            <DocumentRow key={d.id} document={d} title={d.title} />
          ),
        )}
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
