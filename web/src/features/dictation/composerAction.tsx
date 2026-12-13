// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Mic } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import type { ComposerAction, ComposerView } from '../slots';
import { useBrowserDictation } from './browser';
import { useIsGuest } from '../identity';
import { useDictationSettings } from './queries';
import { useRecordedDictation } from './recorder';
import './dictation.css';

/** The composer's microphone, as the workspace's dictation says: the
 * action button while there is nothing to send, pressed while it
 * listens or records, with a status line under the text. Off, while the
 * settings load and in a browser that cannot (Firefox has no recognition)
 * there is none, nor for a guest in service mode, and the button is Send.
 * Sending while it listens or records stops it first (beforeSend). An
 * end-to-end encrypted channel's composer never runs this action (the
 * manifest has no sealed one). */
export const dictationAction: ComposerAction = function useDictationAction(context) {
  const settings = useDictationSettings().data;
  // The organization pays the service; guests dictate in the browser only.
  const guest = useIsGuest();
  const mode = settings?.mode;
  const browser = useBrowserDictation(context, mode === 'browser');
  const recorder = useRecordedDictation(context, mode === 'service');
  const { t } = useTranslation();
  if (mode === 'browser' && browser.supported) return browserView(browser, t);
  if (mode === 'service' && recorder.supported && !guest)
    return serviceView(recorder, settings?.host ?? '', t);
  return {};
};

type Translate = ReturnType<typeof useTranslation>['t'];

/** Listening in the browser; a send drops the guesses and goes after. */
function browserView(browser: ReturnType<typeof useBrowserDictation>, t: Translate): ComposerView {
  return {
    emptyAction: {
      label: t('dictation.dictate'),
      icon: <Mic aria-hidden />,
      title: browser.on ? t('dictation.stop') : t('dictation.browserTitle'),
      on: browser.on,
      press: browser.toggle,
    },
    hint: browser.on && <Status text={t('dictation.listening')} />,
    error: browser.error,
    ...(browser.on && {
      beforeSend: () => {
        browser.forSend();
        return 'later' as const;
      },
    }),
  };
}

/** Recording for the service at host; a send stops it and holds the
 * message until its text is in. */
function serviceView(
  recorder: ReturnType<typeof useRecordedDictation>,
  host: string,
  t: Translate,
): ComposerView {
  const recording = recorder.state === 'recording';
  // Pressed from the press on: a second press while the browser asks for
  // the microphone cancels.
  const on = recording || recorder.state === 'starting';
  return {
    emptyAction: {
      label: t('dictation.dictate'),
      icon: <Mic aria-hidden />,
      title: on ? t('dictation.stop') : t('dictation.serviceTitle', { host }),
      on,
      press: recorder.toggle,
    },
    busy: recorder.state === 'transcribing',
    hint:
      recorder.state === 'idle' || recorder.state === 'starting' ? undefined : (
        <Status
          text={t(recording ? 'dictation.recording' : 'dictation.transcribing')}
          time={recording ? recorder.seconds : undefined}
        />
      ),
    error: recorder.error,
    ...(recording && {
      beforeSend: () => {
        recorder.stop();
        return 'hold' as const;
      },
    }),
  };
}

/** Under the text: listening, recording with its time, or writing down.
 * The live region says the state once; the seconds are for the eye. */
function Status({ text, time }: { text: string; time?: number | undefined }) {
  return (
    <p className="dictation-status">
      <span className="dictation-dot" aria-hidden />
      <span role="status">{text}</span>
      {time !== undefined && (
        <span className="dictation-time" aria-hidden>
          {Math.floor(time / 60)}:{String(time % 60).padStart(2, '0')}
        </span>
      )}
    </p>
  );
}
