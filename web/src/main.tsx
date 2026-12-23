// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';

import { App } from './app/App';
import { showBootFailure } from './app/failures/bootFailure';
import {
  reportClientError,
  reportStartFailure,
  watchClientErrors,
} from './app/failures/clientErrors';
import { queryClient } from './app/router';
import { meQuery } from './features/identity';
import '@data-insights-ai/ui/styles.css';
import './app/styles.css';
import { initI18n } from './i18n/i18n';
import { appRegistration, watchStaleChunks, watchTyping } from './worker/register';
import { installTrustedTypes } from './app/trustedTypes';
import { connectionLost, connectionUp, keepQueriesCurrent } from './realtime/status';

async function start(): Promise<void> {
  // Before any worker or library reaches a Trusted Types sink.
  installTrustedTypes();
  if (import.meta.env.MODE === 'mock') {
    const { worker } = await import('./mocks/browser');
    const { mockRealtime } = await import('./mocks/realtime');
    const { setRealtimeSource } = await import('./realtime/source');
    setRealtimeSource(mockRealtime);
    // The browser tests play someone else's message through this, and hold
    // an assistant's answer open, streamed at their pace, while they look at it.
    const { mockMessageFromBob } = await import('./features/chat/mocks/fromBob');
    const { holdMockAnswers, releaseMockAnswers, setMockAnswerPace } =
      await import('./features/assistant/mocks/answers');
    // And play a server whose inbox this build cannot read. A mock page
    // runs as "dev", which no server's release forces to reload, so the
    // required update is asked for as ServerRelease would on a breaking one.
    const { mockBobWrites } = await import('./features/documents/mocks/documents');
    const { mockUnreadableInbox } = await import('./mocks/unreadable');
    const { mockServerAway } = await import('./mocks/away');
    const { requireServerRelease } = await import('./worker/register');
    // What the page reported of its failures (reportClientError).
    const { clientErrors } = await import('./mocks/clientErrors');
    Object.assign(window, {
      mockMessageFromBob,
      mockBobWrites,
      mockUnreadableInbox,
      // The realtime connection goes and comes back with the server, as
      // Centrifuge's does; the browser stays online.
      mockServerAway: (now: boolean) => {
        mockServerAway(now);
        if (now) connectionLost();
        else connectionUp();
      },
      mockClientErrors: () => clientErrors,
      mockRequiredUpdate: () => {
        requireServerRelease();
      },
      holdMockAnswers,
      releaseMockAnswers,
      setMockAnswerPace,
    });
    // The demo answers typing with Bob's, so "is typing" shows in one window.
    const { organizing } = await import('./features/chat/mocks/organizing');
    organizing.echoTyping = true;
    // Vite's own files pass through; every API call has a handler.
    await worker.start({ onUnhandledFrame: 'bypass', quiet: true });
  }
  // What fails in a signed-in browser reaches the operators: uncaught
  // errors and unhandled rejections here, what a boundary caught through
  // the root. Before sign-in nothing is reported.
  watchClientErrors(() => {
    const me: unknown = queryClient.getQueryData(meQuery.queryKey);
    return Boolean(me);
  });
  // The app worker (a build only) keeps the shell for offline starts and
  // shows web push; a failed registration leaves the app as it was.
  void appRegistration()?.catch(() => undefined);
  // A build file of an older release that is gone loads the current one.
  // It reloads only while no field holds typed text.
  watchTyping();
  watchStaleChunks();
  keepQueriesCurrent(queryClient);
  await initI18n(navigator.languages);
  const root = document.getElementById('root');
  if (!root) throw new Error('index.html has no #root element');
  createRoot(root, {
    onCaughtError: (error) => {
      reportClientError('boundary', error);
    },
  }).render(
    <StrictMode>
      <App />
    </StrictMode>,
  );
}

// A start that fails (a chunk or the texts did not load) would leave an
// empty page: it shows why, offers to try again and is reported.
start().catch((error: unknown) => {
  reportStartFailure(error);
  const root = document.getElementById('root');
  if (root) showBootFailure(root, navigator.languages);
});
