// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { PDFDocumentLoadingTask, PDFDocumentProxy } from 'pdfjs-dist';

/** The document every PDF opens as in the tests: three pages. */
const threePages = { numPages: 3 } as PDFDocumentProxy;

/** pdf.js's loading task for a document, or for its refusal. */
export function pdfTask(promise: Promise<PDFDocumentProxy>): PDFDocumentLoadingTask {
  // An unhandled refusal would fail the run before the viewer reads it.
  promise.catch(() => undefined);
  return { promise, destroy: () => Promise.resolve() } as PDFDocumentLoadingTask;
}

/** What stands in for pdf.js (features/files/pdf/document): jsdom draws
 * no canvas and runs no pdf.js worker, so every PDF opens as threePages,
 * whose pages draw nothing. The tests check the viewer's wiring, not
 * pdf.js. */
export const fakePdf = {
  loadPdf: vi.fn(() => Promise.resolve(pdfTask(Promise.resolve(threePages)))),
  renderPage: () => () => undefined,
};
