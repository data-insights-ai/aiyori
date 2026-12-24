// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, within } from '@testing-library/react';

import { scrollToEnds } from '../../test/intersection';
import { DocumentPage } from './page/DocumentPage';
import { documentSearch } from './page/documentSearch';

/** The documents' page at its path, for tests of the chat's pages. */
export const documentPage = {
  path: '/channels/$channelId/documents/$documentId',
  component: DocumentPage,
  validateSearch: documentSearch,
};

/** A step that writes text at a position. */
export const typed = (pos: number, text: string) => ({
  stepType: 'replace',
  from: pos,
  to: pos,
  slice: { content: [{ type: 'text', text }] },
});
/** Scrolls to a live block, by its name, which loads its data then. */
export async function seenBlock(name: string) {
  const block = await screen.findByRole('region', { name });
  scrollToEnds();
  return within(block);
}
