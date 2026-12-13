// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useQuery } from '@tanstack/react-query';
import { useCallback, useEffect, useRef } from 'react';

import { connectionTopic, type RealtimeEvent } from '../../realtime/contract';
import { useTopic } from '../../realtime/useTopic';
import {
  offerServerRelease,
  requireServerRelease,
  settleServerRelease,
} from '../../worker/register';
import { forgetReload, healthQuery, incompatible, loadedRelease, outdated } from './release';

/**
 * Watches the release the server runs, on every signed-in page whatever
 * it shows (Shell): asked when the page opens and again whenever the
 * person comes back to it (the window shown or focused again), the
 * connection returns, or realtime connects again after it was lost (a
 * server restarted by a deploy), so a page left open learns of a release:
 * no timer, and one request at a time, since several of these come
 * together. Another release makes the worker fetch its build, which the
 * update dialog then offers (register.ts); one this page's code cannot
 * work with (incompatible) the dialog requires (RequiredUpdate).
 */
export function ServerRelease() {
  const { data, refetch } = useQuery(healthQuery);
  const again = useCallback(() => {
    void refetch({ cancelRefetch: false });
  }, [refetch]);
  // The first opening is the page's own start, which asked already.
  const opened = useRef(false);
  useTopic(
    connectionTopic,
    useCallback(
      (event: RealtimeEvent) => {
        if (event.type !== 'connection.opened') return;
        if (opened.current) again();
        opened.current = true;
      },
      [again],
    ),
  );
  useEffect(() => {
    const shown = () => {
      if (document.visibilityState === 'visible') again();
    };
    window.addEventListener('focus', shown);
    document.addEventListener('visibilitychange', shown);
    return () => {
      window.removeEventListener('focus', shown);
      document.removeEventListener('visibilitychange', shown);
    };
  }, [again]);
  const loaded = loadedRelease();
  const behind = data !== undefined && outdated(data, loaded);
  const required = data !== undefined && incompatible(data, loaded);
  const known = data !== undefined;
  useEffect(() => {
    // Before the first answer nothing is known, also not that the page
    // fits: a required reload's note stays for the dialog to read.
    if (!known) return;
    if (required) {
      requireServerRelease();
      return;
    }
    settleServerRelease();
    forgetReload();
    if (behind) offerServerRelease();
  }, [known, behind, required]);
  return null;
}
