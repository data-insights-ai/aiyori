// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { PdfDocument, PdfOpening } from '../features/files/pdf/document';

/** The document every PDF opens as in the tests: three pages, which
 * fakePdf never draws, so it never reads one. */
const threePages: PdfDocument = { numPages: 3, getPage: () => new Promise(() => undefined) };

/** pdf.js's opening of a document, or its refusal. */
export function pdfTask(promise: Promise<PdfDocument>): PdfOpening {
  // An unhandled refusal would fail the run before the viewer reads it.
  promise.catch(() => undefined);
  return { promise, destroy: () => Promise.resolve() };
}

/** What stands in for pdf.js (features/files/pdf/document): jsdom draws
 * no canvas and runs no pdf.js worker, so every PDF opens as threePages,
 * whose pages draw nothing. The tests check the viewer's wiring, not
 * pdf.js. */
export const fakePdf = {
  loadPdf: vi.fn(() => Promise.resolve(pdfTask(Promise.resolve(threePages)))),
  renderPage: () => () => undefined,
};
