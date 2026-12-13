// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button } from '@data-insights-ai/ui';
import { Download } from 'lucide-react';
import type { PDFDocumentLoadingTask, PDFDocumentProxy } from 'pdfjs-dist';
import { useCallback, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ZoomDialog } from '../Lightbox';
import { loadPdf, type PdfFailure, pdfFailure, renderPage } from './document';
import './pdf.css';
import '../files.css';

/** A PDF's bytes: downloaded, or downloaded and decrypted. */
export type PdfLoader = (signal: AbortSignal) => Promise<Uint8Array>;

type View =
  | { state: 'opening' }
  | { state: 'open'; doc: PDFDocumentProxy }
  | { state: 'failed'; why: PdfFailure };

/** A PDF read in the app, page by page, in the viewer of images
 * (ZoomDialog), so it is not downloaded to be read. `load` must keep its
 * identity while it is open. Its download is the file at `href`, or, for
 * a file only the page decrypts, the bytes it opened. A PDF that does not
 * open says why, with its download. */
export function PdfViewer({
  open,
  name,
  load,
  href,
  onClose,
}: {
  open: boolean;
  name: string;
  load: PdfLoader;
  href?: string;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const [view, setView] = useState<View>({ state: 'opening' });
  const [index, setIndex] = useState(0);
  const [bytes, setBytes] = useState<Uint8Array>();
  useEffect(() => {
    if (!open) return;
    const abort = new AbortController();
    // A function: the check reads it as it is after each await.
    const gone = () => abort.signal.aborted;
    let task: PDFDocumentLoadingTask | undefined;
    void (async () => {
      try {
        const loaded = await load(abort.signal);
        if (gone()) return;
        // pdf.js takes the bytes it opens over; a download keeps a copy.
        if (href === undefined) setBytes(loaded.slice());
        task = await loadPdf(loaded);
        if (gone()) {
          void task.destroy();
          return;
        }
        const doc = await task.promise;
        if (!gone()) setView({ state: 'open', doc });
      } catch (error) {
        if (!gone()) setView({ state: 'failed', why: pdfFailure(error) });
      }
    })();
    return () => {
      abort.abort();
      // Ends the worker and frees the document's memory.
      void task?.destroy();
    };
  }, [open, load, href]);
  const failed = useCallback(() => {
    setView({ state: 'failed', why: 'broken' });
  }, []);
  const count = view.state === 'open' ? view.doc.numPages : 1;
  return (
    <ZoomDialog
      open={open}
      title={name}
      onClose={() => {
        setView({ state: 'opening' });
        setIndex(0);
        setBytes(undefined);
        onClose();
      }}
      viewKey={String(index)}
      paging={{
        index,
        count,
        go: setIndex,
        previous: t('attachments.pdf.previous'),
        next: t('attachments.pdf.next'),
        place: t('attachments.pdf.place', { n: index + 1, count }),
      }}
      status={view.state === 'open' ? undefined : <Status view={view} />}
      download={<PdfDownload name={name} href={href} bytes={bytes} />}
    >
      {view.state === 'open' && (
        <PdfPage
          doc={view.doc}
          number={index + 1}
          label={t('attachments.pdf.page', { name, n: index + 1 })}
          onFailed={failed}
        />
      )}
    </ZoomDialog>
  );
}

/** That the PDF is opening, or why it did not open. */
function Status({ view }: { view: Exclude<View, { state: 'open' }> }) {
  const { t } = useTranslation();
  if (view.state === 'opening')
    return (
      <p className="pdf-status" role="status">
        {t('attachments.pdf.opening')}
      </p>
    );
  return (
    <p className="pdf-status" role="alert">
      {t(view.why === 'password' ? 'attachments.pdf.password' : 'attachments.pdf.failed')}
    </p>
  );
}

/** One page, drawn on a canvas as an image of the page. */
function PdfPage({
  doc,
  number,
  label,
  onFailed,
}: {
  doc: PDFDocumentProxy;
  number: number;
  label: string;
  onFailed: () => void;
}) {
  const ref = useRef<HTMLCanvasElement>(null);
  useEffect(() => {
    const canvas = ref.current;
    if (!canvas) return;
    return renderPage(doc, number, canvas, onFailed);
  }, [doc, number, onFailed]);
  return <canvas ref={ref} className="att-lightbox-image pdf-page" role="img" aria-label={label} />;
}

function PdfDownload({
  name,
  href,
  bytes,
}: {
  name: string;
  href: string | undefined;
  bytes: Uint8Array | undefined;
}) {
  const { t } = useTranslation();
  const label = (
    <>
      <Download aria-hidden />
      {t('attachments.download')}
    </>
  );
  if (href !== undefined)
    return (
      <Button variant="secondary" href={href} download={name}>
        {label}
      </Button>
    );
  if (bytes === undefined) return null;
  return (
    <Button
      variant="secondary"
      onClick={() => {
        const url = URL.createObjectURL(
          new Blob([new Uint8Array(bytes)], { type: 'application/pdf' }),
        );
        const link = document.createElement('a');
        link.href = url;
        link.download = name;
        link.click();
        // The download starts after this task; revoking at once can cancel it.
        setTimeout(() => {
          URL.revokeObjectURL(url);
        }, 0);
      }}
    >
      {label}
    </Button>
  );
}
