// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useQueryClient } from '@tanstack/react-query';
import { useCallback, useEffect, useRef } from 'react';

import {
  type DraftRequest,
  fitsKeepalive,
  saveDraftOnExit,
  useDraftAt,
  useSaveDraft,
} from './queries';

/** How long the composer waits after the last keystroke before it saves
 * the draft; tests set it to 0. */
export const draftTiming = { delay: 800 };

/**
 * Keeps the composer's text as the person's draft for this place on the
 * server, so it follows them to other devices: the stored draft fills an
 * untouched composer once, and the text is saved a moment after typing
 * stops (an empty text removes the draft, as after sending). A save still
 * pending when the composer goes away is made at once, and one pending
 * when the page goes away (closed, reloaded, left) is sent so that it
 * outlives the page. A draft too large for that is saved as the page is
 * hidden, which comes first while the page still runs.
 */
export function useSavedDraft(
  channelId: string,
  threadRootId: string | undefined,
  text: string,
  setText: (text: string) => void,
) {
  const { loaded, draft } = useDraftAt(channelId, threadRootId);
  const client = useQueryClient();
  const save = useLastSaveWins();
  // The text the server holds, so an unchanged text is not saved again.
  const stored = useRef<string | undefined>(undefined);
  const pending = useRef<Pending | undefined>(undefined);

  useEffect(() => {
    if (!loaded || stored.current !== undefined) return;
    stored.current = draft?.markdown ?? '';
    if (draft?.markdown && text === '') setText(draft.markdown);
  }, [loaded, draft, text, setText]);

  useEffect(() => {
    if (stored.current === undefined || text.trimEnd() === stored.current) {
      pending.current = undefined;
      return;
    }
    const body = {
      channelId,
      markdown: text,
      ...(threadRootId === undefined ? {} : { threadRootId }),
    };
    const small = fitsKeepalive(body);
    const flush = (onExit: boolean) => {
      pending.current = undefined;
      stored.current = text.trim() === '' ? '' : text.trimEnd();
      if (onExit && small) saveDraftOnExit(client, body);
      else save(body);
    };
    pending.current = { flush, small };
    const timer = setTimeout(() => {
      flush(false);
    }, draftTiming.delay);
    return () => {
      clearTimeout(timer);
    };
  }, [text, channelId, threadRootId, save, client]);

  useEffect(() => {
    const onPageHide = () => {
      pending.current?.flush(true);
    };
    const onHidden = () => {
      if (document.visibilityState === 'hidden' && pending.current?.small === false) {
        pending.current.flush(false);
      }
    };
    window.addEventListener('pagehide', onPageHide);
    document.addEventListener('visibilitychange', onHidden);
    return () => {
      window.removeEventListener('pagehide', onPageHide);
      document.removeEventListener('visibilitychange', onHidden);
      pending.current?.flush(false);
    };
  }, []);
}

/** The save waiting for typing to pause, and whether its draft fits a
 * keepalive request. */
interface Pending {
  flush: (onExit: boolean) => void;
  small: boolean;
}

/**
 * Saves one draft at a time, so the newest text is the one kept: a save
 * asked for while another is on its way waits for it, and of those
 * waiting only the newest is sent. Two saves sent at once could arrive in
 * either order, and an older text would replace a newer one.
 */
function useLastSaveWins() {
  const { mutateAsync } = useSaveDraft();
  const queue = useRef<{ busy: boolean; next?: DraftRequest | undefined }>({ busy: false });
  return useCallback(
    (body: DraftRequest) => {
      const q = queue.current;
      if (q.busy) {
        q.next = body;
        return;
      }
      q.busy = true;
      const send = (b: DraftRequest) => {
        void mutateAsync(b)
          .catch(() => undefined) // the mutation keeps its error
          .finally(() => {
            const next = q.next;
            q.next = undefined;
            if (next) send(next);
            else q.busy = false;
          });
      };
      send(body);
    },
    [mutateAsync],
  );
}
