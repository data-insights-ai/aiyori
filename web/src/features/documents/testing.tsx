// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { DocumentPage } from './page/DocumentPage';
import { documentSearch } from './page/documentSearch';

/** The documents' page at its path, for tests of the chat's pages. */
export const documentPage = {
  path: '/channels/$channelId/documents/$documentId',
  component: DocumentPage,
  validateSearch: documentSearch,
};
