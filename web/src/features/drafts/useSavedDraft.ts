// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef } from 'react';

import type { ComposerContext } from '../slots';
import {
  bodyOf,
  draftTiming,
  type DraftPlace,
  merged,
  save,
  saved,
  setStoredAt,
  storedAt,
  unsaved,
} from './keeper';
import { draftKey, fitsKeepalive, readDraft, saveDraftOnExit } from './queries';

/**
 * Keeps the composer's text as the person's draft for this place on the
 * server, so it follows them to other devices: the server's draft fills
 * the composer, also anew when it changed elsewhere while nothing was
 * written here, and the text is saved a moment after typing stops (an
 * empty text removes the draft, as after sending). While a message is on
 * its way the draft waits: its text comes back should it fail. A text not
 * saved yet when the composer goes away is saved at once (keeper.ts), and
 * one still waiting when the page goes away (closed, reloaded, left) is
 * sent so that it outlives the page. A draft too large for that is saved
 * as the page is hidden, which comes first while the page still runs.
 */
export function useSavedDraft(context: ComposerContext) {
  const { channelId, threadRootId, text, replaceText, sending } = context;
  const client = useQueryClient();
  // The place and its text, for what runs after a render or the composer.
  const place = useRef<DraftPlace>(context);
  useEffect(() => {
    place.current = context;
  });
  const { data: server } = useQuery({
    queryKey: draftKey(channelId, threadRootId),
    queryFn: async () => {
      await saved(client, place.current);
      return readDraft(channelId, threadRootId);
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
    const waiting = () => {
      const p = place.current;
      const all = p.kept.unsent();
      return unsaved(all, storedAt(p)) ? bodyOf(p, all) : undefined;
    };
    const onPageHide = () => {
      const body = waiting();
      if (body && fitsKeepalive(body)) saveDraftOnExit(client, body);
    };
    const onHidden = () => {
      if (document.visibilityState !== 'hidden') return;
      const body = waiting();
      if (body && !fitsKeepalive(body)) void save(client, place.current);
    };
    window.addEventListener('pagehide', onPageHide);
    document.addEventListener('visibilitychange', onHidden);
    return () => {
      window.removeEventListener('pagehide', onPageHide);
      document.removeEventListener('visibilitychange', onHidden);
      // A message still on its way may yet give its text back.
      const p = place.current;
      if (unsaved(p.kept.unsent(), storedAt(p))) void save(client, p);
    };
  }, [client]);
}
