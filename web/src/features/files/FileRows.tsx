// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { Download, ExternalLink, MessageSquareText } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { regional } from '../../i18n/regional';
import { FileIcon, ImagePreview, scanNote } from './AttachmentList';
import { formatSize } from './format';
import { isPdf, PdfButton } from './pdf';
import { type Attachment, contentUrl, unchecked } from './queries';
import './files.css';

/**
 * Files as a list, as Mattermost's channel files: a small preview of an
 * image (which opens large) or a file's icon, its name, size and `detail`
 * (who shared it, when); then opening it: a PDF in the app's viewer, a
 * text, a video or a sound in the browser (an image opens large from its
 * preview); the message it came with, and its download. For a list of
 * many files; a message shows its own as previews and cards
 * (AttachmentList).
 */
export function FileRows({
  files,
  label,
}: {
  files: { attachment: Attachment; detail: string }[];
  label: string;
}) {
  const { t, i18n } = useTranslation();
  if (files.length === 0) return null;
  return (
    <ul className="file-rows" aria-label={label}>
      {files.map(({ attachment: a, detail }) => (
        <li key={a.id} className="file-row">
          {a.inline && a.state === 'ready' && !unchecked(a) ? (
            <ImagePreview attachment={a} className="file-row-thumb" />
          ) : (
            <FileIcon size="lg" />
          )}
          <span className="file-row-text">
            <span className="file-row-name">{a.name}</span>
            <span className="file-row-detail">
              {formatSize(a.size, t, regional(i18n.language))} · {detail}
            </span>
            {scanNote(a, t) && <span className="file-row-detail">{scanNote(a, t)}</span>}
          </span>
          {a.state === 'ready' && isPdf(a.contentType) && <PdfButton attachment={a} />}
          {a.state === 'ready' && !a.inline && opens(a.contentType) && (
            <Button
              variant="ghost"
              size="sm"
              iconOnly
              aria-label={t('attachments.openFile', { name: a.name })}
              title={t('attachments.openFile', { name: a.name })}
              render={<a href={contentUrl(a.id)} target="_blank" rel="noopener" />}
            >
              <ExternalLink aria-hidden />
            </Button>
          )}
          {a.messageId && (
            <Button
              variant="ghost"
              size="sm"
              iconOnly
              aria-label={t('attachments.showMessage', { name: a.name })}
              title={t('attachments.showMessage', { name: a.name })}
              render={<Link to="/messages/$messageId" params={{ messageId: a.messageId }} />}
            >
              <MessageSquareText aria-hidden />
            </Button>
          )}
          {a.state === 'ready' && (
            <Button
              variant="ghost"
              size="sm"
              iconOnly
              aria-label={t('attachments.downloadFile', { name: a.name })}
              title={t('attachments.downloadFile', { name: a.name })}
              render={<a href={contentUrl(a.id)} download={a.name} />}
            >
              <Download aria-hidden />
            </Button>
          )}
        </li>
      ))}
    </ul>
  );
}

/** Whether the browser shows a file of this type itself. */
function opens(contentType: string): boolean {
  return /^(text\/|video\/|audio\/)/.test(contentType);
}
