// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Message } from '../../chat';
import { useOpened } from '../../encryption';
import { titleOf, useOpenDocument } from '../encrypted';
import type { Document } from '../queries';
import { Card } from './Card';
import { DocumentRow } from './DocumentRow';

/** The document a sealed message stands for, where the message itself says
 * so: the server alone could put another one under it. */
export function SealedCard({ message, document }: { message: Message; document: Document }) {
  const opened = useOpened(message).data;
  const own =
    opened?.state === 'open' &&
    opened.misplaced !== true &&
    opened.payload.document?.id === document.id;
  const state = useOpenDocument(own ? document : undefined)?.state;
  if (!own) return null;
  return <Card document={document} title={titleOf(state) ?? opened.payload.text} />;
}

/** A sealed document in the list, by its title as this device reads it. */
export function SealedRow({ document }: { document: Document }) {
  return <DocumentRow document={document} title={titleOf(useOpenDocument(document)?.state)} />;
}
