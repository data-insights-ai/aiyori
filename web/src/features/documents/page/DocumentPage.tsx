// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Loading } from '@data-insights-ai/ui';
import { getRouteApi, Link } from '@tanstack/react-router';
import { ArrowLeft, History, MessageSquare } from 'lucide-react';
import { type CSSProperties, type ReactNode, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { usePageTitle } from '../../../app/pageTitle';
import { ErrorText } from '../../../ui/ErrorText';
import { useUpClick } from '../../../ui/navigation/backStack';
import { isMissing, MissingPage } from '../../../ui/page/missing';
import { useThreadOverChannel } from '../../../ui/media';
import { type Channel, useChannel, useTitle } from '../../chat';
import { ThreadPanel } from '../../chat/threads';
import { useMe } from '../../identity';
import { DocumentEditor } from '../editor';
import { type Document, type DocumentWithText, useDocuments, useDocumentText } from '../queries';
import { forgetDocument, type Shelf, takeShelf } from '../together';
import { VersionsPane } from '../versions';
import { DocumentMenu } from './DocumentMenu';
import type { DocumentSearch } from './documentSearch';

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
  const { shelf, startAgain, round } = useShelf(documentId, me);
  const [again, setAgain] = useState(false);
  usePageTitle(text.data?.title ?? t('documents.kind'));
  const missing = isMissing(text.error) || isMissing(channel.error);
  useEffect(() => {
    // Nothing of it stays on the device of who may not read it any more.
    if (missing && me !== undefined) forgetDocument(me, documentId);
  }, [missing, me, documentId]);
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
  usePageTitle(now.title);
  const { beside, comment, block } = route.useSearch();
  const navigate = route.useNavigate();
  const show = (search: DocumentSearch) => {
    void navigate({ search, replace: true });
  };
  const close = () => {
    show({});
  };
  const writes = channel.mayPost === true && !channel.archived;
  const me = useMe().data?.id ?? '';
  const place = useTitle()(channel, me);
  return (
    <Pane
      label={now.title}
      beside={
        beside === 'comments' ? (
          <ThreadPanel
            channel={channel}
            channelTitle={place}
            backTo={now.title}
            rootId={document.messageId}
            me={me}
            target={comment}
            onClose={close}
          />
        ) : (
          beside === 'versions' && <VersionsPane document={now} writes={writes} onClose={close} />
        )
      }
    >
      {shelf ? (
        <DocumentEditor
          key={round}
          document={document}
          title={now.title}
          shelf={shelf}
          editable={writes}
          onStartAgain={onStartAgain}
          comment={comment}
          block={block}
          onComment={(messageId) => {
            show({ beside: 'comments', comment: messageId });
          }}
          head={(people, standing) => (
            <DocumentHead
              document={now}
              channel={channel}
              place={place}
              people={people}
              standing={standing}
              beside={beside}
              onBeside={(next) => {
                show(next === beside ? {} : { beside: next });
              }}
            />
          )}
        />
      ) : (
        <Loading label={t('ui.loading')} />
      )}
    </Pane>
  );
}

/** Lays the page out as a conversation is: the same frame and head, and
 * what stands beside the text where a thread does. */
function Pane({
  label,
  beside,
  children,
}: {
  label: string;
  beside?: ReactNode;
  children: ReactNode;
}) {
  const over = useThreadOverChannel();
  return (
    <div
      className={beside ? 'chat has-thread' : 'chat'}
      style={{ '--thread-width': '26rem' } as CSSProperties}
    >
      <section className="chat-pane chat-main" aria-label={label} inert={Boolean(beside) && over}>
        {children}
      </section>
      {beside}
    </div>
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

function DocumentHead({
  document,
  channel,
  place,
  people,
  standing,
  beside,
  onBeside,
}: {
  document: Document;
  channel: Channel;
  place: string;
  people: ReactNode;
  standing: ReactNode;
  beside: DocumentSearch['beside'];
  onBeside: (beside: 'comments' | 'versions') => void;
}) {
  const { t } = useTranslation();
  const up = useUpClick();
  return (
    <header className="chat-head">
      <Button
        variant="ghost"
        size="sm"
        iconOnly
        aria-label={t('documents.back', { name: place })}
        title={t('documents.back', { name: place })}
        render={
          <Link
            to="/channels/$channelId"
            params={{ channelId: document.channelId }}
            replace
            onClick={up}
          />
        }
      >
        <ArrowLeft aria-hidden />
      </Button>
      <div className="chat-head-text">
        <h1 className="document-title">{document.title}</h1>
        {people}
      </div>
      <div className="chat-head-actions">
        {standing}
        <Button
          variant="ghost"
          size="sm"
          iconOnly
          aria-label={t('documents.comments.title')}
          title={t('documents.comments.title')}
          aria-pressed={beside === 'comments'}
          onClick={() => {
            onBeside('comments');
          }}
        >
          <MessageSquare aria-hidden />
        </Button>
        <Button
          variant="ghost"
          size="sm"
          iconOnly
          aria-label={t('documents.versions.title')}
          title={t('documents.versions.title')}
          aria-pressed={beside === 'versions'}
          onClick={() => {
            onBeside('versions');
          }}
        >
          <History aria-hidden />
        </Button>
        <DocumentMenu document={document} channel={channel} />
      </div>
    </header>
  );
}
