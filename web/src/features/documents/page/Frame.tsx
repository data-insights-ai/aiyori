// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { ArrowLeft, History, MessageSquare } from 'lucide-react';
import type { CSSProperties, ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { useThreadOverChannel } from '../../../ui/media';
import { useUpClick } from '../../../ui/navigation/backStack';
import type { Channel } from '../../chat';
import type { OpenDocument } from '../encrypted';
import type { Document } from '../queries';
import { DocumentMenu } from './DocumentMenu';
import type { DocumentSearch } from './documentSearch';

/** Lays the page out as a conversation is: the same frame and head, and
 * what stands beside the text where a thread does. */
export function Pane({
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

/** The document's name, whether all is saved, and what one opens beside
 * it. */
export function DocumentHead({
  document,
  channel,
  place,
  people,
  standing,
  beside,
  onBeside,
  open,
}: {
  document: Document;
  channel: Channel;
  place: string;
  people: ReactNode;
  standing: ReactNode;
  beside: DocumentSearch['beside'];
  onBeside: (beside: 'comments' | 'versions') => void;
  /** A sealed one as this device has it. */
  open?: OpenDocument | undefined;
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
          className="document-beside"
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
          className="document-beside"
          aria-label={t('documents.versions.title')}
          title={t('documents.versions.title')}
          aria-pressed={beside === 'versions'}
          onClick={() => {
            onBeside('versions');
          }}
        >
          <History aria-hidden />
        </Button>
        <DocumentMenu document={document} channel={channel} open={open} />
      </div>
    </header>
  );
}
