// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Editor } from '@tiptap/core';
import { useEffect } from 'react';

import {
  composerPlace,
  dropQuote,
  takeReplyRequest,
  useQuoteMessage,
  useQuoting,
  useReplyRequest,
} from '../actions';
import { type Message, type NewMessage, usePostMessage } from '..';

/** How a message leaves: as a quote of the message the composer quotes
 * (focusing the text when one is chosen), or as a plain post. */
export function useOutgoing(channelId: string, threadRootId: string | undefined, fieldId: string) {
  const post = usePostMessage(channelId);
  const quote = useQuoteMessage();
  const place = composerPlace(channelId, threadRootId);
  const quoting = useQuoting(place);
  useEffect(() => {
    if (quoting) document.getElementById(fieldId)?.focus();
  }, [quoting, fieldId]);
  return {
    quoting,
    dropQuote: () => {
      dropQuote(place);
    },
    busy: post.isPending || quote.isPending,
    // Offline, the change waits for the connection (the query client
    // pauses it) and goes out when it returns.
    waiting: post.isPaused || quote.isPaused,
    error: post.error ?? quote.error,
    send: (body: NewMessage, onSent: (m: Message) => void) => {
      if (!quoting) {
        post.mutate(body, { onSuccess: onSent });
        return;
      }
      quote.mutate(
        { messageId: quoting.id, body: { ...body, channelId } },
        {
          onSuccess: (m) => {
            dropQuote(place);
            onSent(m);
          },
        },
      );
    },
  };
}

/** Focuses a thread's reply field once it is there, when a reply on a
 * message asked for it (`requestReply`). */
export function useReplyField(threadRootId: string | undefined, editor: Editor | undefined) {
  const asked = useReplyRequest(threadRootId);
  useEffect(() => {
    if (!asked || !editor || threadRootId === undefined) return;
    // The editor is handed over before its view is mounted (EditForm too).
    const frame = requestAnimationFrame(() => {
      if (editor.isDestroyed) return;
      editor.commands.focus('end');
      takeReplyRequest(threadRootId);
    });
    return () => {
      cancelAnimationFrame(frame);
    };
  }, [asked, editor, threadRootId]);
}
