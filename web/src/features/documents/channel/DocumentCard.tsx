// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { FileText } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import type { Message } from '../../chat';
import { documentLink } from './documentLink';
import { useDocumentOf } from './useDocumentOf';
import { useEdited } from './useEdited';
import './documents.css';

/** The document a message stands for, under it: its title now and a way to
 * open it. */
export function DocumentCard({ message }: { message: Message }) {
  const { t } = useTranslation();
  const edited = useEdited();
  const own = message.threadRootId === undefined && message.ciphertext === undefined;
  const document = useDocumentOf(message.channelId, own ? message.id : undefined);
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
