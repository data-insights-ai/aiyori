// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { FileText } from 'lucide-react';
import { useEffect } from 'react';
import { useTranslation } from 'react-i18next';

import type { Message } from '../../chat';
import { documentLink } from './documentLink';
import { useDocuments } from '../queries';
import { useEdited } from './useEdited';
import './documents.css';

/** The document a message stands for, under it: its title now and a way to
 * open it. All messages of a conversation share its list of documents; an
 * older page of it is read only for a message older than those listed,
 * whose ids, like the messages', grow with time. */
export function DocumentCard({ message }: { message: Message }) {
  const { t } = useTranslation();
  const edited = useEdited();
  const own = message.threadRootId === undefined && message.ciphertext === undefined;
  const { data, hasNextPage, isFetching, fetchNextPage } = useDocuments(message.channelId, own);
  const all = data?.pages.flatMap((p) => p.items) ?? [];
  const document = own ? all.find((d) => d.messageId === message.id) : undefined;
  const oldest = all.at(-1)?.messageId;
  const older = own && hasNextPage && !isFetching && oldest !== undefined && message.id < oldest;
  useEffect(() => {
    if (older) void fetchNextPage();
  }, [older, fetchNextPage]);
  if (!document || message.deleted) return null;
  return (
    <div className="document-card">
      <FileText aria-hidden />
      <span className="document-card-text">
        <strong>{document.title}</strong>
        <span className="hint">{edited(document)}</span>
      </span>
      <Button
        variant="secondary"
        size="sm"
        aria-label={t('documents.openNamed', { title: document.title })}
        render={<Link {...documentLink(document)} />}
      >
        {t('documents.open')}
      </Button>
    </div>
  );
}
