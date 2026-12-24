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
import { forgetSealed, useKnownSealed } from '../encrypted';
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
  const me = useMe().data?.id;
  const { text, channel, error, as } = useOpening(channelId, documentId, me);
  const { shelf, startAgain, round } = useShelf(documentId, me);
  const [again, setAgain] = useState(false);
  if (as === 'missing')
    return (
      <MissingPage
        kind={t('documents.kind')}
        title={t('documents.missing')}
        body={t('documents.missingBody')}
      />
    );
  if (as === 'refused')
    return (
      <MissingPage
        kind={t('documents.kind')}
        title={t('documents.encrypted.refused')}
        body={t('documents.encrypted.refusedBody')}
      />
    );
  if (!as || !text.data || !channel)
    return (
      <Pane label={t('documents.kind')}>
        <ErrorText error={error} inset="surface" />
        {!error && <Loading label={t('ui.loading')} />}
      </Pane>
    );
  if (as === 'sealed') return <EncryptedSheet document={text.data} channel={channel} />;
  return (
    <Sheet
      document={text.data}
      channel={channel}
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

/** The document the address names, and as what it opens; undefined until
 * that is known. */
function useOpening(channelId: string, documentId: string, me: string | undefined) {
  const text = useDocumentText(documentId);
  const channel = useChannel(channelId);
  const engine = useEngine();
  const missing = isMissing(text.error) || isMissing(channel.error);
  const plain = channel.data?.encrypted === false;
  const known = useKnownSealed(documentId, plain);
  // Of a conversation the person left, what was sealed stays as its
  // messages do.
  const gone = isMissing(text.error) && channel.data?.encrypted === true;
  useEffect(() => {
    if (!missing || me === undefined) return;
    // Nothing of it stays on the device of who may not read it any more.
    forgetDocument(me, documentId);
    if (gone && engine)
      forgetSealed(engine, { channelId, id: documentId });
  }, [missing, gone, me, engine, channelId, documentId]);
  const as = () => {
    if (missing) return 'missing';
    if (!text.data || !channel.data) return undefined;
    // The address names the conversation, the server only the document: one
    // of another conversation is not opened by this one's rules.
    if (text.data.channelId !== channelId) return 'missing';
    if (isSealed(text.data)) return 'sealed';
    // What the server could read is none of an encrypted conversation's, nor
    // one this device had sealed, and nothing is written into it.
    if (!plain || known.data === true) return 'refused';
    return known.data === false ? 'plain' : undefined;
  };
  const error = text.error ?? channel.error ?? known.error;
  return { text, channel: channel.data, error, as: as() };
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
  const { frame, head, writes, comment, block, onComment } = useSheet(now, channel);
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
        block={block}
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
