// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { toast } from '@data-insights-ai/ui';
import type { Editor } from '@tiptap/core';
import {
  type MutationCache,
  useMutation,
  useMutationState,
  useQueryClient,
} from '@tanstack/react-query';
import { useNavigate } from '@tanstack/react-router';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { saysError } from '../../../../ui/failedChanges';
import { useKeptState, writeKept } from '../../../../ui/keptState';
import { accountSignal } from '../../../identity';
import {
  composerPlace,
  dropQuote,
  returnQuote,
  takeReplyRequest,
  useQuoteMessage,
  useQuoting,
  useReplyRequest,
} from '../../actions';
import { type Message, type NewMessage, placeLink, usePostMessage } from '../..';
import { giveTextBack, joined, textAt, writeTextAt } from './text';

/** A message on its way: its text as the composer showed it, how it goes,
 * and what gives back what went with it when it fails. */
interface Leaving {
  text: string;
  /** What is posted; none for an action that sends it its own way. */
  body?: object;
  deliver: () => Promise<unknown>;
  giveBack: () => void;
}

/** What the composer reads of a message the server took. */
type Posted = Pick<Message, 'id' | 'notAsked'>;

/** The posts the server has taken. Such a message is on its way until the
 * feed shows it, but its text is no draft any more. */
const taken = new WeakSet<object>();
const take = (body: object) => {
  taken.add(body);
};

const sendingKey = (place: string) => ['chat', 'sending', place] as const;
const failedKey = (place: string) => `failed:${place}`;

/** The places whose composer is on the page, by how many. */
const shown = new Map<string, number>();

function useShown(place: string) {
  useEffect(() => {
    shown.set(place, (shown.get(place) ?? 0) + 1);
    return () => {
      shown.set(place, (shown.get(place) ?? 1) - 1);
    };
  }, [place]);
}

/** The messages of a place on their way, the first sent first. */
const leaving = (cache: MutationCache, place: string) =>
  cache.findAll({ mutationKey: sendingKey(place), status: 'pending' });

/**
 * How the messages of one composer leave: as a quote of the message it
 * quotes (focusing the text when one is chosen), as a plain post, or as
 * an action sends them instead. They go one after another, in the order
 * they were sent, while the person writes on. A message that fails comes
 * back to its place, also after the person left it, and a toast says so
 * where its composer is no longer shown. `name` is what the place is
 * called.
 */
export function useOutgoing(p: {
  channelId: string;
  threadRootId: string | undefined;
  fieldId: string;
  name: string;
}) {
  const { channelId, threadRootId, fieldId } = p;
  const post = usePostMessage(channelId, take);
  const quote = useQuoteMessage(take);
  const place = composerPlace(channelId, threadRootId);
  const quoting = useQuoting(place);
  const cache = useQueryClient().getMutationCache();
  const [error = null, setError] = useKeptState<Error>(failedKey(place));
  const report = useReport(p);
  // Whoever is signed in as the composer opens sends from it.
  const [account] = useState(accountSignal);
  useShown(place);
  useEffect(() => {
    if (quoting) document.getElementById(fieldId)?.focus();
  }, [quoting, fieldId]);
  const { mutate } = useMutation({
    mutationKey: sendingKey(place),
    // One at a time, so they arrive in the order they were sent.
    scope: { id: `sending:${place}` },
    mutationFn: async (message: Leaving) => {
      account.throwIfAborted();
      try {
        await message.deliver();
      } catch (e) {
        // Signed out meanwhile: the text is not the next account's.
        account.throwIfAborted();
        // Said here or in the composer, for the post it called too.
        saysError(e);
        giveTextBack(place, message.text);
        message.giveBack();
        writeKept(failedKey(place), e);
        if (!shown.get(place)) report();
        throw e;
      }
    },
  });
  const paused = useMutationState({
    filters: { mutationKey: sendingKey(place), status: 'pending' },
    select: (m) => m.state.isPaused,
  });
  const run = (message: Leaving) => {
    setError(undefined);
    mutate(message);
  };
  return {
    quoting,
    dropQuote: () => {
      dropQuote(place);
    },
    sending: paused.length > 0,
    // Offline, the messages wait for the connection (the query client
    // pauses them) and go out when it returns. One that only waits for
    // the message before it has one that is not paused.
    waiting: paused.length > 0 && paused.every(Boolean),
    error,
    /** Posts the message, or its quote; onSent hears it as posted. */
    post: (
      body: NewMessage,
      message: Omit<Leaving, 'deliver' | 'body'>,
      onSent: (m: Posted) => void,
    ) => {
      dropQuote(place);
      const sent = { ...body, channelId };
      run({
        text: message.text,
        body: quoting ? sent : body,
        deliver: async () => {
          const posted = await (quoting
            ? quote.mutateAsync({ messageId: quoting.id, body: sent })
            : post.mutateAsync(body));
          account.throwIfAborted();
          onSent(posted);
        },
        giveBack: () => {
          if (quoting) returnQuote(place, quoting);
          message.giveBack();
        },
      });
    },
    run,
    kept: keptAt(cache, place),
  };
}

/** What is written at a place and what is still on its way from it, for a
 * draft that outlives the page (ComposerContext.kept). */
const keptAt = (cache: MutationCache, place: string) => ({
  text: () => textAt(place),
  replace: (text: string) => {
    writeTextAt(place, text);
  },
  unsent: () =>
    joined([
      ...leaving(cache, place)
        .map((m) => m.state.variables as Leaving)
        .filter((m) => !m.body || !taken.has(m.body))
        .map((m) => m.text),
      textAt(place),
    ]),
  settled: () => settled(cache, place),
});

/** Resolves once no message of the place is on its way. */
function settled(cache: MutationCache, place: string): Promise<void> {
  if (leaving(cache, place).length === 0) return Promise.resolve();
  return new Promise((resolve) => {
    const stop = cache.subscribe(() => {
      if (leaving(cache, place).length > 0) return;
      stop();
      resolve();
    });
  });
}

/** Says in a toast that a message of the place was not sent, with the way
 * back to it. */
function useReport(p: { channelId: string; threadRootId: string | undefined; name: string }) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  return () => {
    toast({
      title: t('chat.composer.notSent', { place: p.name }),
      action: {
        label: t('chat.composer.notSentOpen'),
        onClick: () => void navigate(placeLink(p.channelId, p.threadRootId)),
      },
    });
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
