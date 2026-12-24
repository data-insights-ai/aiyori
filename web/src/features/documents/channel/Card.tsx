// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { FileText } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import type { Document } from '../queries';
import { documentLink } from './documentLink';
import { useEdited } from './useEdited';
import './documents.css';

/** A document's title, who edited it last, and the way to open it. */
export function Card({ document, title }: { document: Document; title: string }) {
  const { t } = useTranslation();
  const edited = useEdited();
  return (
    <div className="document-card">
      <FileText aria-hidden />
      <span className="document-card-text">
        <strong>{title}</strong>
        <span className="hint">{edited(document)}</span>
      </span>
      <Button
        variant="secondary"
        size="sm"
        aria-label={t('documents.openNamed', { title })}
        render={<Link {...documentLink(document)} />}
      >
        {t('documents.open')}
      </Button>
    </div>
  );
}
