// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { PDFDocumentProxy } from 'pdfjs-dist';

/** Where the build serves pdf.js's data from the app's origin
 * (web/vite/pdfAssets.ts). */
const assets = '/pdfjs/';

/** The most pixels one page's canvas holds: a page fills the window at
 * twice its pixel density, for zoom, up to this, which bounds the memory
 * of the one page shown at a time (32 MB) under what phones allow. */
const maxPixels = 2 ** 23;

/** The largest image in a PDF it decodes, in pixels (256 MB decoded), so
 * one image cannot take a phone tab's memory: an A4 scan at 600 dpi or an
 * A3 at 400 fits; a larger image is left out and its page shows without
 * it (Download gives the file). The cap is per image, not per page, so
 * many images on one page together can still be more. */
const maxImagePixels = 2 ** 26;

/** What the viewer uses of an open PDF. */
export type PdfDocument = Pick<PDFDocumentProxy, 'numPages' | 'getPage'>;

/** What the viewer uses of a PDF while it opens: the document, or how
 * to stop opening it. */
export interface PdfOpening {
  promise: Promise<PdfDocument>;
  destroy: () => Promise<void>;
}

/** Why a PDF did not open. */
export type PdfFailure = 'password' | 'broken';

/** Opens a PDF's bytes with pdf.js, which loads only now, with the viewer
 * (the chat's bundle does not carry it). Its worker is a file of the
 * build, from the app's origin, as the page's policy requires. Only the
 * pages render: no forms (XFA), no scripts (pdf.js runs a PDF's scripts
 * only in a sandbox this app does not load) and no annotation layer, so
 * a link in the PDF goes nowhere. The page's policy allows no
 * WebAssembly; the image decoders run as JavaScript. The bytes are
 * handed to pdf.js's worker and gone from here after. */
export async function loadPdf(bytes: Uint8Array): Promise<PdfOpening> {
  const [pdfjs, worker] = await Promise.all([
    import('pdfjs-dist'),
    import('pdfjs-dist/build/pdf.worker.min.mjs?url'),
  ]);
  pdfjs.GlobalWorkerOptions.workerSrc = worker.default;
  const base = new URL(assets, window.location.origin).href;
  return pdfjs.getDocument({
    data: bytes,
    enableXfa: false,
    useWasm: false,
    wasmUrl: `${base}wasm/`,
    cMapUrl: `${base}cmaps/`,
    standardFontDataUrl: `${base}standard_fonts/`,
    maxImageSize: maxImagePixels,
    // What it repairs in a PDF is no concern of the console's.
    verbosity: pdfjs.VerbosityLevel.ERRORS,
  });
}

/** Why opening failed: pdf.js names a password-protected PDF. */
export function pdfFailure(error: unknown): PdfFailure {
  return error instanceof Error && error.name === 'PasswordException' ? 'password' : 'broken';
}

/** Draws one page (from 1) on the canvas, as large as the window at twice
 * its density for zooming, within maxPixels. It returns how to stop. */
export function renderPage(
  doc: PdfDocument,
  number: number,
  canvas: HTMLCanvasElement,
  onFailed: () => void,
): () => void {
  // A function: the check reads it as it is after each await.
  const stopping = new AbortController();
  const stopped = () => stopping.signal.aborted;
  let stop: (() => void) | undefined;
  void (async () => {
    try {
      const page = await doc.getPage(number);
      if (stopped()) return;
      const fitted = page.getViewport({ scale: 1 });
      const scale = Math.min(
        (window.innerWidth * window.devicePixelRatio * 2) / fitted.width,
        Math.sqrt(maxPixels / (fitted.width * fitted.height)),
      );
      const viewport = page.getViewport({ scale });
      canvas.width = Math.floor(viewport.width);
      canvas.height = Math.floor(viewport.height);
      const task = page.render({ canvas, viewport });
      stop = () => {
        task.cancel();
        page.cleanup();
      };
      await task.promise;
    } catch (error) {
      if (!stopped() && !(error instanceof Error && error.name === 'RenderingCancelledException'))
        onFailed();
    }
  })();
  return () => {
    stopping.abort();
    stop?.();
    // Safari keeps a canvas's memory until it is made empty.
    canvas.width = 0;
    canvas.height = 0;
  };
}
