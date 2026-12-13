// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Pressable } from '@data-insights-ai/ui';
import { Download, Eye } from 'lucide-react';
import { type ReactNode, useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { type Attachment, contentUrl, fetchContent } from '../queries';
import { PdfViewer } from './PdfViewer';
import '../files.css';

/** Whether the app shows a file in its PDF viewer: the server names the
 * type from the bytes. */
export function isPdf(contentType: string): boolean {
  return contentType === 'application/pdf';
}

/** A message's PDF: the card opens it in the viewer, the button beside it
 * downloads it. `children` is the card's face (AttachmentList). */
export function PdfCard({ attachment, children }: { attachment: Attachment; children: ReactNode }) {
  const { t } = useTranslation();
  return (
    <span className="att-card pdf-card">
      <OpensPdf attachment={attachment}>
        {(open) => (
          // Named by its face, as seen (WCAG 2.5.3); it opens a dialog.
          <Pressable layout="block" className="pdf-card-open" aria-haspopup="dialog" onClick={open}>
            {children}
          </Pressable>
        )}
      </OpensPdf>
      <Button
        variant="ghost"
        size="sm"
        iconOnly
        aria-label={t('attachments.downloadFile', { name: attachment.name })}
        title={t('attachments.downloadFile', { name: attachment.name })}
        render={<a href={contentUrl(attachment.id)} download={attachment.name} />}
      >
        <Download aria-hidden />
      </Button>
    </span>
  );
}

/** A list's button that opens a PDF in the viewer (FileRows). */
export function PdfButton({ attachment }: { attachment: Attachment }) {
  const { t } = useTranslation();
  const label = t('attachments.pdf.view', { name: attachment.name });
  return (
    <OpensPdf attachment={attachment}>
      {(open) => (
        <Button
          variant="ghost"
          size="sm"
          iconOnly
          aria-label={label}
          title={label}
          aria-haspopup="dialog"
          onClick={open}
        >
          <Eye aria-hidden />
        </Button>
      )}
    </OpensPdf>
  );
}

/** What opens an attachment's PDF, and the viewer it opens. */
function OpensPdf({
  attachment,
  children,
}: {
  attachment: Attachment;
  children: (open: () => void) => ReactNode;
}) {
  const [open, setOpen] = useState(false);
  const { id } = attachment;
  const load = useCallback((signal: AbortSignal) => fetchContent(id, signal), [id]);
  return (
    <>
      {children(() => {
        setOpen(true);
      })}
      <PdfViewer
        open={open}
        name={attachment.name}
        load={load}
        href={contentUrl(id)}
        onClose={() => {
          setOpen(false);
        }}
      />
    </>
  );
}
