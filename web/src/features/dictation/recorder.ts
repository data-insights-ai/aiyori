// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useCallback, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { Explained } from '../../api/problem';
import type { ComposerContext } from '../slots';
import { spokenLanguage, useStopWhenLeft } from './leaving';
import { transcribe } from './queries';

/** A recording stops by itself after two minutes, which the server's
 * 4 MiB hold at every browser's bitrate. */
export const maxSeconds = 120;

/** The containers browsers record, the first one supported taken:
 * WebM with Opus (Chrome, Firefox), Ogg, MP4 (Safari). */
const types = ['audio/webm;codecs=opus', 'audio/webm', 'audio/ogg;codecs=opus', 'audio/mp4'];

/** Whether this browser can record. */
export function canRecord(): boolean {
  return typeof MediaRecorder !== 'undefined' && 'mediaDevices' in navigator;
}

/** idle, waiting for the microphone (the browser may be asking the
 * person), recording, or the server writing it down. */
type State = 'idle' | 'starting' | 'recording' | 'transcribing';

/** Ends a microphone stream, so the browser's recording light goes out. */
function release(stream: MediaStream) {
  for (const track of stream.getTracks()) track.stop();
}

/** Opens the microphone and a recorder on it; null when `still` says the
 * start was cancelled meanwhile, and then the microphone is released.
 * What the browser refuses is thrown as words a person can act on. */
async function openRecorder(still: () => boolean): Promise<MediaRecorder | null> {
  let stream: MediaStream;
  try {
    stream = await navigator.mediaDevices.getUserMedia({ audio: true });
  } catch {
    throw new Explained('dictation.error.notAllowed');
  }
  if (!still()) {
    release(stream);
    return null;
  }
  try {
    const type = types.find((t) => MediaRecorder.isTypeSupported(t));
    return new MediaRecorder(stream, type === undefined ? {} : { mimeType: type });
  } catch {
    release(stream);
    throw new Explained('dictation.error.failed');
  }
}

/** Dictation through the workspace's speech-to-text service: the browser
 * records, and on stop the server has the service write it down
 * (transcribeAudio); the text goes in at the caret. It stops on a second
 * press, on Escape, when the field loses the focus and after two minutes.
 * Sending while it records stops it instead, and the text goes into the
 * draft, which the person then sends. */
export function useRecordedDictation(context: ComposerContext, wanted: boolean) {
  const { i18n } = useTranslation();
  const [error, setError] = useState<Error | null>(null);
  const [writing, setWriting] = useState(false);
  const mic = useMicrophone(context.fieldId, wanted, setError, (audio) => {
    setWriting(true);
    const piece = context.insertion();
    transcribe(audio, spokenLanguage(i18n.language).code)
      .then((text) => {
        if (text === '') setError(new Explained('dictation.error.nothingHeard'));
        else piece.set(text);
      })
      .catch((e: unknown) => {
        setError(e instanceof Error ? e : new Error(String(e)));
      })
      .finally(() => {
        piece.end();
        setWriting(false);
      });
  });
  const state: State = writing ? 'transcribing' : mic.state;
  return {
    supported: canRecord(),
    state,
    seconds: mic.seconds,
    error,
    toggle: () => {
      if (!writing) mic.toggle();
    },
    stop: mic.stop,
  };
}

/** The microphone's recording: a press starts it, and a press while the
 * browser asks for the microphone cancels; leaving the conversation or a
 * change of the mode drops it. Whatever ends it, the microphone is
 * released; `onAudio` gets what a stop kept. */
function useMicrophone(
  fieldId: string,
  wanted: boolean,
  setError: (e: Error | null) => void,
  onAudio: (audio: Blob) => void,
) {
  const [state, setState] = useState<'idle' | 'starting' | 'recording'>('idle');
  const recorder = useRef<MediaRecorder>(undefined);
  // Each start takes the next number; a start whose number is no longer
  // the latest when the microphone comes was cancelled.
  const attempt = useRef(0);
  // Set when the recording goes nowhere: the hook left, or the mode changed.
  const dropped = useRef(false);
  const stop = useCallback(() => {
    attempt.current += 1;
    if (recorder.current?.state === 'recording') recorder.current.stop();
  }, []);
  const isDropped = () => dropped.current;
  const drop = useCallback(() => {
    dropped.current = true;
    stop();
  }, [stop]);
  useStopWhenLeft(fieldId, state === 'recording', stop);
  const seconds = useElapsed(state === 'recording', stop);
  useEffect(() => {
    if (!wanted) drop();
  }, [wanted, drop]);
  useEffect(() => drop, [drop]);
  const record = (r: MediaRecorder) => {
    const chunks: Blob[] = [];
    r.ondataavailable = (event) => {
      chunks.push(event.data);
    };
    r.onstop = () => {
      release(r.stream);
      recorder.current = undefined;
      setState('idle');
      const audio = new Blob(chunks, { type: r.mimeType });
      if (!dropped.current && audio.size > 0) onAudio(audio);
    };
    recorder.current = r;
    r.start();
    setState('recording');
    // The text goes to the caret, and leaving the field stops (useStopWhenLeft).
    document.getElementById(fieldId)?.focus();
  };
  const start = async () => {
    attempt.current += 1;
    const mine = attempt.current;
    const still = () => mine === attempt.current;
    dropped.current = false;
    setError(null);
    setState('starting');
    try {
      const r = await openRecorder(still);
      if (r) record(r);
      // A drop while waiting (read anew: it came during the await) leaves
      // no press to set the button back.
      else if (isDropped()) setState('idle');
    } catch (e: unknown) {
      // A refusal after a drop: nothing to say, but the button is not pressed.
      if (!still()) {
        if (isDropped()) setState('idle');
        return;
      }
      setError(e instanceof Error ? e : new Error(String(e)));
      setState('idle');
    }
  };
  return {
    state,
    seconds,
    stop,
    toggle: () => {
      if (state === 'idle') {
        void start();
        return;
      }
      stop();
      if (state === 'starting') setState('idle');
    },
  };
}

/** The seconds a recording runs, counted for the eye; at maxSeconds it
 * stops by itself, so no recording outgrows the server's cap. */
function useElapsed(running: boolean, stop: () => void): number {
  const [seconds, setSeconds] = useState(0);
  useEffect(() => {
    if (!running) return;
    const tick = window.setInterval(() => {
      setSeconds((s) => s + 1);
    }, 1000);
    const cap = window.setTimeout(stop, maxSeconds * 1000);
    return () => {
      window.clearInterval(tick);
      window.clearTimeout(cap);
      // The next recording counts from 0 again.
      setSeconds(0);
    };
  }, [running, stop]);
  return seconds;
}
