// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useCallback, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { Explained } from '../../api/problem';
import type { ComposerContext, Insertion } from '../slots';
import { spokenLanguage, useStopWhenLeft } from './leaving';

/** The Web Speech API's recognition, as far as dictation uses it; DOM's
 * types do not have it yet. */
interface Recognition {
  lang: string;
  continuous: boolean;
  interimResults: boolean;
  start: () => void;
  stop: () => void;
  abort: () => void;
  onresult: ((event: RecognitionResults) => void) | null;
  onerror: ((event: { error: string }) => void) | null;
  onend: (() => void) | null;
}

interface RecognitionResults {
  resultIndex: number;
  results: ArrayLike<ArrayLike<{ transcript: string }> & { isFinal: boolean }>;
}

type RecognitionClass = new () => Recognition;

/** The browser's recognition, if it has one: Chrome, Edge and Safari do
 * (Chrome and Edge prefixed), Firefox does not. */
export function recognitionClass(): RecognitionClass | undefined {
  const w = window as unknown as Record<string, RecognitionClass | undefined>;
  return w.SpeechRecognition ?? w.webkitSpeechRecognition;
}

/** Why the recognition stopped, in words a person can act on. */
function failure(code: string): Error | null {
  if (code === 'aborted') return null;
  if (code === 'not-allowed' || code === 'service-not-allowed')
    return new Explained('dictation.error.notAllowed');
  if (code === 'no-speech') return new Explained('dictation.error.nothingHeard');
  if (code === 'network') return new Explained('dictation.error.network');
  return new Explained('dictation.error.failed');
}

/** Dictation by the browser's own recognition, in the UI's language: the
 * words go into the text at the caret as they are heard, each phrase's
 * guesses replaced by its final text. It stops on a second press, on
 * Escape, when the field loses the focus, and when the message is sent,
 * which then carries the final words only. */
export function useBrowserDictation(context: ComposerContext, wanted: boolean) {
  const { i18n } = useTranslation();
  const [on, setOn] = useState(false);
  const [error, setError] = useState<Error | null>(null);
  const running = useRef<Recognition>(undefined);
  // The words heard but not final yet, in the text until they are.
  const guess = useRef<Insertion>(undefined);
  const Class = recognitionClass();
  const stop = useCallback((now = false) => {
    if (now) running.current?.abort();
    else running.current?.stop();
  }, []);
  useStopWhenLeft(context.fieldId, on, stop);
  useEffect(() => {
    if (!wanted) running.current?.abort();
  }, [wanted]);
  useEffect(() => () => running.current?.abort(), []);
  const start = () => {
    if (!Class) return;
    const r = new Class();
    r.lang = spokenLanguage(i18n.language).tag;
    r.continuous = true;
    r.interimResults = true;
    r.onresult = (event) => {
      let heard = '';
      for (let i = event.resultIndex; i < event.results.length; i++) {
        const result = event.results[i];
        const words = result?.[0]?.transcript.trim() ?? '';
        if (!result?.isFinal) {
          heard = `${heard} ${words}`.trim();
          continue;
        }
        const piece = guess.current ?? context.insertion();
        piece.set(words);
        piece.end();
        guess.current = undefined;
      }
      if (heard === '') return;
      guess.current ??= context.insertion();
      guess.current.set(heard);
    };
    r.onerror = (event) => {
      setError(failure(event.error));
    };
    r.onend = () => {
      guess.current?.end();
      guess.current = undefined;
      running.current = undefined;
      setOn(false);
    };
    setError(null);
    running.current = r;
    r.start();
    setOn(true);
    // The words go to the caret, and leaving the field stops (useStopWhenLeft).
    document.getElementById(context.fieldId)?.focus();
  };
  return {
    supported: Class !== undefined,
    on,
    error,
    // By the running recognition, not the render's state: a second press
    // before the next render stops what the first started.
    toggle: () => {
      if (running.current) stop();
      else start();
    },
    /** Before a send: listening stops at once, the guesses leave the text
     * and only the final words go; what is still heard goes nowhere. */
    forSend: () => {
      const r = running.current;
      if (r) r.onresult = null;
      guess.current?.set('');
      stop(true);
      setOn(false);
    },
  };
}
