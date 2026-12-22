// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useEffect, useRef, useState } from 'react';

import type { ComposerView } from '../../../slots';

/** Why Schedule or Send email is off: the draft quotes a message, has
 * what only Aiyori shows (a GIF) for an email, or files without text. */
type BlockedBy = 'quote' | 'added' | 'text';

/** What the action button does instead of sending now (Schedule, Send
 * email), and why a draft with something in it is what that cannot take:
 * a quote, what an action adds (a GIF, which an email would carry as raw
 * Markdown), or files without text (a scheduled message has text);
 * `blocked` when it takes nothing of the draft, an empty one included. */
export function insteadOf(
  views: readonly ComposerView[],
  draft: { text: string; markdown: string; files: number },
  quoting: boolean,
) {
  const sendAs = views.find((v) => v.sendAs)?.sendAs;
  const blank = draft.markdown.trim() === '';
  const added = sendAs?.external === true && draft.markdown !== draft.text;
  const why: BlockedBy | undefined =
    sendAs === undefined
      ? undefined
      : quoting
        ? 'quote'
        : added
          ? 'added'
          : blank && draft.files > 0
            ? 'text'
            : undefined;
  return { sendAs, why, blocked: sendAs !== undefined && (why !== undefined || blank) };
}

/** Sending, after what an action does first (beforeSend): 'hold' keeps
 * the message back, 'later' sends it after the next render, once the
 * action's change of the text is in; without one it goes at once. */
export function useHeldSend(views: readonly ComposerView[], now: () => void) {
  const [asked, setAsked] = useState(0);
  const latest = useRef(now);
  useEffect(() => {
    latest.current = now;
  });
  useEffect(() => {
    if (asked > 0) latest.current();
  }, [asked]);
  return () => {
    const first = views.map((v) => v.beforeSend?.());
    if (first.includes('hold')) return;
    if (first.includes('later')) setAsked((n) => n + 1);
    else now();
  };
}
