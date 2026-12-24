// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { lazy, Suspense } from 'react';

import { type Message, useSealing } from '../../chat';
import { isSealed } from '../queries';
import { Card } from './Card';
import { useDocumentOf } from './useDocumentOf';

// It brings the text's schema along, which a plain conversation's list of
// messages does not need.
const SealedCard = lazy(() => import('./sealedShown').then((m) => ({ default: m.SealedCard })));

/** The document a message stands for, under it: its title now and a way to
 * open it. In an encrypted conversation what the server calls a plain one
 * shows as none. */
export function DocumentCard({ message }: { message: Message }) {
  const first = message.threadRootId === undefined;
  const document = useDocumentOf(message.channelId, first ? message.id : undefined);
  const sealing = useSealing(message.channelId);
  if (!document || message.deleted || sealing === 'unknown') return null;
  const sealed = message.ciphertext !== undefined && isSealed(document);
  if (sealing === 'plain')
    return sealed ? null : <Card document={document} title={document.title} />;
  if (!sealed) return null;
  return (
    <Suspense fallback={null}>
      <SealedCard message={message} document={document} />
    </Suspense>
  );
}
