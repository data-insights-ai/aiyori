// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef, useState } from 'react';

import { accountSignal } from '../identity';
import type { ComposerContext } from '../slots';
import {
  draftTiming,
  type DraftPlace,
  merged,
  save,
  saved,
  setStoredAt,
  storedAt,
  unsaved,
  watch,
} from './keeper';
import { draftKey, readDraft } from './queries';

/**
 * Keeps the composer's text as the person's draft for this place on the
 * server, so it follows them to other devices: the server's draft fills
 * the composer, also anew when it changed elsewhere while nothing was
 * written here, and the text is saved a moment after typing stops (an
 * empty text removes the draft, as after sending). While a message is on
 * its way the draft waits: its text comes back should it fail. When the
 * composer goes away its text is saved at once, and when the page does,
 * the text of every place not saved yet (keeper.ts).
 */
export function useSavedDraft(context: ComposerContext) {
  const { channelId, threadRootId, text, replaceText, sending } = context;
  const client = useQueryClient();
  // Whoever is signed in as the composer opens writes in it.
  const [account] = useState(accountSignal);
  // The place and its text, for what runs after a render or the composer.
  const place = useRef<DraftPlace>({ ...context, account });
  useEffect(() => {
    place.current = { ...context, account };
  });
  const { data: server } = useQuery({
    queryKey: draftKey(channelId, threadRootId),
    queryFn: async () => {
      await saved(place.current);
      account.throwIfAborted();
      return readDraft(channelId, threadRootId, account);
    },
  });

  useEffect(() => {
    if (server === undefined || sending) return;
    const p = place.current;
    const now = p.kept.text();
    const next = merged(now, storedAt(p), server);
    setStoredAt(p, server);
    if (next !== now) replaceText(next);
    // Runs for what the server says, not for what is typed since.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [server, sending]);

  useEffect(() => {
    if (sending || !unsaved(text, storedAt(place.current))) return;
    const timer = setTimeout(() => void save(client, place.current), draftTiming.delay);
    return () => {
      clearTimeout(timer);
    };
  }, [text, sending, client]);

  useEffect(() => {
    watch(client, place.current);
    return () => {
      // Also when nothing is unsaved yet: a message still on its way takes
      // the stored draft with it, or gives its text back.
      void save(client, place.current);
    };
  }, [client]);
}
