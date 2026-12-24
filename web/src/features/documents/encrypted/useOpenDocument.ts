// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useQuery } from '@tanstack/react-query';
import { useCallback, useEffect, useSyncExternalStore } from 'react';

import type { RealtimeEvent } from '../../../realtime/contract';
import { useTopic } from '../../../realtime/useTopic';
import { useEngine } from '../../encryption';
import { type Document, documentKeys, isSealed } from '../queries';
import { type OpenDocument, openDocumentOf, type OpenState, startInTurn } from './openDocument';

const never = () => () => undefined;
const nothing = () => undefined;

/** A sealed document as this device has it; undefined for a plain one, or
 * none. It is kept up to date while something shows it. `waits` leaves
 * opening it to the caller, who may have edits to open it with. */
export function useOpenDocument(
  document: Document | undefined,
  waits = false,
): { open: OpenDocument; state: OpenState } | undefined {
  const engine = useEngine();
  const open =
    engine && document && isSealed(document) ? openDocumentOf(engine, document) : undefined;
  const state = useSyncExternalStore(open?.subscribe ?? never, open?.state ?? nothing);
  useEffect(() => {
    if (open && !waits) startInTurn(open);
  }, [open, waits]);
  useTopic(
    open && `channel:${open.of.channelId}`,
    useCallback((event: RealtimeEvent) => open?.hear(event), [open]),
  );
  return open && state && { open, state };
}

/** The title of a sealed document as this device reads it. */
export const titleOf = (state: OpenState | undefined) => state?.shown.stood?.held.text.title;

/** Whether this device ever had a document as a sealed one: whatever the
 * server says of it now, it is not opened as one it can read. */
export function useKnownSealed(documentId: string, asks: boolean) {
  const engine = useEngine();
  return useQuery({
    queryKey: [...documentKeys.text(documentId), 'sealed'],
    enabled: asks && engine !== undefined,
    staleTime: 0,
    gcTime: 0,
    networkMode: 'always',
    queryFn: () => engine?.knowsDocument(documentId) ?? false,
  });
}
