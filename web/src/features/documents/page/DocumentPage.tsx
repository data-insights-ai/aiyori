// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Loading } from '@data-insights-ai/ui';
import { getRouteApi } from '@tanstack/react-router';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { isMissing, MissingPage } from '../../../ui/page/missing';
import { type Channel, useChannel } from '../../chat';
import { useEngine } from '../../encryption';
import { useMe } from '../../identity';
import { DocumentEditor } from '../editor';
import { type DocumentWithText, isSealed, useDocuments, useDocumentText } from '../queries';
import { forgetDocument, type Shelf, takeShelf } from '../together';
import { EncryptedSheet } from './EncryptedSheet';
import { Pane } from './Frame';
import { useSheet } from './useSheet';

const route = getRouteApi('/signed-in/channels/$channelId/documents/$documentId');

/** /channels/$channelId/documents/$documentId: one document, which the
 * people of its conversation write together. */
export function DocumentPage() {
  const { channelId, documentId } = route.useParams();
  return <OneDocument key={documentId} channelId={channelId} documentId={documentId} />;
}

function OneDocument({ channelId, documentId }: { channelId: string; documentId: string }) {
  const { t } = useTranslation();
  const text = useDocumentText(documentId);
  const channel = useChannel(channelId);
  const me = useMe().data?.id;
  const engine = useEngine();
  const { shelf, startAgain, round } = useShelf(documentId, me);
  const [again, setAgain] = useState(false);
  const missing = isMissing(text.error) || isMissing(channel.error);
  const plain = channel.data?.encrypted === false;
  useEffect(() => {
    if (!missing || me === undefined) return;
    // Nothing of it stays on the device of who may not read it any more.
    forgetDocument(me, documentId);
    if (!plain) engine?.forgetDocument(channelId, documentId).catch(() => undefined);
  }, [missing, plain, me, engine, channelId, documentId]);
  if (missing)
    return (
      <MissingPage
        kind={t('documents.kind')}
        title={t('documents.missing')}
        body={t('documents.missingBody')}
      />
    );
  if (!text.data || !channel.data)
    return (
      <Pane label={t('documents.kind')}>
        <ErrorText error={text.error ?? channel.error} inset="surface" />
        {!text.error && !channel.error && <Loading label={t('ui.loading')} />}
      </Pane>
    );
  if (isSealed(text.data)) return <EncryptedSheet document={text.data} channel={channel.data} />;
  // What the server could read is none of an encrypted conversation's, and
  // nothing is written into it.
  if (!plain)
    return (
      <MissingPage
        kind={t('documents.kind')}
        title={t('documents.encrypted.refused')}
        body={t('documents.encrypted.refusedBody')}
      />
    );
  return (
    <Sheet
      document={text.data}
      channel={channel.data}
      shelf={again ? undefined : shelf}
      round={round}
      onStartAgain={() => {
        setAgain(true);
        void text.refetch().then(() => {
          startAgain();
          setAgain(false);
        });
      }}
    />
  );
}

/** The document's head and text, once this device's shelf is known. */
function Sheet({
  document,
  channel,
  shelf,
  round,
  onStartAgain,
}: {
  document: DocumentWithText;
  channel: Channel;
  shelf: Shelf | undefined;
  /** Counts how often the text was started again. */
  round: number;
  onStartAgain: () => void;
}) {
  const { t } = useTranslation();
  // The list hears of a new title; the text is read once.
  const listed = useDocuments(document.channelId).data?.pages.flatMap((p) => p.items);
  const now = listed?.find((d) => d.id === document.id) ?? document;
  const { frame, head, writes, comment, onComment } = useSheet(now, channel);
  return frame(
    shelf ? (
      <DocumentEditor
        key={round}
        document={document}
        title={now.title}
        shelf={shelf}
        editable={writes}
        onStartAgain={onStartAgain}
        comment={comment}
        onComment={onComment}
        head={head}
      />
    ) : (
      <Loading label={t('ui.loading')} />
    ),
  );
}

/** This device's shelf for the document while the page is open. */
function useShelf(documentId: string, me: string | undefined) {
  const [taken, setTaken] = useState<{ by: string; shelf: Shelf }>();
  const [round, setRound] = useState(0);
  useEffect(() => {
    if (me === undefined) return;
    const open = new AbortController();
    void takeShelf(me, documentId, open.signal).then((shelf) => {
      if (!open.signal.aborted) setTaken({ by: me, shelf });
    });
    return () => {
      open.abort();
    };
  }, [documentId, me]);
  // Never one person's for the next.
  const shelf = taken?.by === me ? taken?.shelf : undefined;
  return {
    shelf,
    round,
    startAgain: () => {
      shelf?.clear();
      setRound((n) => n + 1);
    },
  };
}
