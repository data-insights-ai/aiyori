// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import '@testing-library/jest-dom/vitest';
import { dismissToast } from '@data-insights-ai/ui';
import { onlineManager } from '@tanstack/react-query';
import i18next from 'i18next';
import { cleanup, configure, waitFor } from '@testing-library/react';

import { initI18n, languages, loadLanguage } from '../i18n/i18n';
import { mockRealtime } from '../mocks/realtime';
import { setRealtimeSource } from '../realtime/source';
import { invalidatorSettings } from '../realtime/invalidator';
import { resetRealtimeStatus } from '../realtime/status';
import { draftTiming } from '../features/drafts';
import { endAccount } from '../features/identity';
import { resetMocks } from '../mocks/handlers';
import { server } from '../mocks/server';
import { loadEditor } from '../features/chat/composer/lazyParts';
import { loadMarkdown } from '../features/chat/markdown/Markdown';
import { preloadSlots } from '../features/slots';
import { resetChime } from '../features/notify/inbox/chime';
import { resetNotAsked } from '../features/chat/answers/notAsked';
import { resetTyping } from '../features/chat/presence/typing';
import { resetWatching } from '../features/chat/presence/watching';
import { resetKept } from '../ui/keptState';
import { resetComposerRequests } from '../features/chat/actions/messageActionQueries';
import { forgetEngines } from '../features/encryption/engineClient';
import { resetSealedChannels } from '../features/encryption/sealedChannels';
import { updateStore } from '../worker/register';
import { ManualIntersectionObserver } from './intersection';
import { typeIntoEditorsAtTheirCaret } from './editorTyping';
// Installs the app's features, whose slots and events the pages under test read.
import '../app/features';

// pdf.js stands in as test/pdf.ts says, mocked here for every file: a
// worker runs file after file on the modules it loaded (isolate: false),
// so a test file's own mock missed the viewer an earlier file had loaded
// with the real pdf.js, which fails in jsdom.
vi.mock('../features/files/pdf/document', async (original) => ({
  ...(await original<typeof import('../features/files/pdf/document')>()),
  ...(await import('./pdf')).fakePdf,
}));

// jsdom cannot leave for another site; a test reads where the app sent
// the browser from this mock.
vi.mock('../ui/navigation/leave', () => ({ leaveFor: vi.fn() }));

// A waitFor or findBy waits for its check to hold, however busy the
// machine: its limit only catches a hang (AGENTS.md, tests). It stays
// below the test's own limit (vite.config.ts), so a check that never
// holds fails with its message and the page, not as a timed-out test.
configure({ asyncUtilTimeout: 100_000 });

// jsdom has no layout; the router's scroll restoration calls this.
window.scrollTo = () => undefined;
Element.prototype.scrollIntoView = () => undefined;
// The window under test is the one in front (jsdom says so only while an
// element has the focus); a test of one behind others spies on it.
document.hasFocus = () => true;
// The message feed's virtualizer scrolls its frame with it, which a test
// can watch.
Element.prototype.scrollTo = () => undefined;
// Nor does it measure text: the composer's editor (ProseMirror) asks where
// the caret and a point are.
const noRects = () => Object.assign([], { item: () => null }) as unknown as DOMRectList;
Range.prototype.getClientRects = noRects;
Range.prototype.getBoundingClientRect = () => new DOMRect();
Object.assign(Text.prototype, { getClientRects: noRects });
document.elementFromPoint = () => null;
// An element on the page has a box, as laid out in a browser, unless it
// is not shown: hidden, inert, in a closed dialog or details (but its
// summary), or with display none on it or what holds it. The design
// system gives the first shown field of a panel the focus as it opens.
Element.prototype.getClientRects = function (this: Element) {
  return Object.assign(shown(this) ? [new DOMRect()] : [], { item: () => null });
};
typeIntoEditorsAtTheirCaret();

function shown(element: Element): boolean {
  if (!element.isConnected || element.closest('[hidden], [inert], dialog:not([open])'))
    return false;
  for (let at: Element | null = element; at; at = at.parentElement) {
    if (getComputedStyle(at).display === 'none') return false;
    const details = at.parentElement;
    if (details instanceof HTMLDetailsElement && !details.open && at.tagName !== 'SUMMARY')
      return false;
  }
  return true;
}
// Nor does it observe sizes, which the design system's shell and toolbars
// use to fit their content.
class NoResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}
// Nor does it see what scrolls into view, which a list watches to load its
// next page; a test brings the ends into view (test/intersection.ts).
Object.assign(globalThis, {
  ResizeObserver: NoResizeObserver,
  IntersectionObserver: ManualIntersectionObserver,
});
// Without layout every element is 0px tall. The message feed's frame says it
// is tall, so the virtualizer renders every row (each measured as 0px); it
// reads clientHeight (@tanstack/react-virtual 3.14.21 and later), the feed
// its own offsetHeight. Its content fills it by a pixel: a feed shorter
// than its frame loads pages by itself (useLoadShortFeed), and a test
// brings the ends into view instead (test/intersection.ts).
const frameSize = { offsetHeight: 100_000, clientHeight: 100_000, scrollHeight: 100_001 };
for (const [side, size] of Object.entries(frameSize))
  Object.defineProperty(HTMLElement.prototype, side, {
    configurable: true,
    get(this: HTMLElement) {
      return this.classList.contains('msg-frame') ? size : 0;
    },
  });
// Nor media queries: every test runs at a desk's width.
Object.assign(window, {
  matchMedia: (media: string) => ({
    matches: false,
    media,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
  }),
});
// Nor modal dialogs, which the design system's dialogs and the
// attachments' lightbox open.
Object.assign(HTMLDialogElement.prototype, {
  showModal(this: HTMLDialogElement) {
    this.open = true;
  },
  close(this: HTMLDialogElement) {
    this.open = false;
    this.dispatchEvent(new Event('close'));
  },
});

// Nor the top layer: jsdom hides every popover and cannot show one, and the
// design system's menus, flyouts and toasts are popovers that render only
// while open.
Object.assign(HTMLElement.prototype, {
  showPopover: () => undefined,
  hidePopover: () => undefined,
});
document.head.append(
  Object.assign(document.createElement('style'), { textContent: '[popover] { display: block; }' }),
);

setRealtimeSource(mockRealtime);
// Drafts save only as the composer goes, not after a pause in typing: a
// save per typed key, with its refetch, made typing slow on a busy machine.
// The tests of drafts set the pause to 0 themselves.
draftTiming.delay = 60_000;
// The unread counts, presence and statuses refetch at once, not after
// their production windows.
invalidatorSettings.costlyWindowMs = 0;
invalidatorSettings.newestEveryMs = 0;

// The mocks date their data back from now ("5 minutes ago", "yesterday"):
// every test runs at the same midday, so a day separator or a relative time
// reads the same at any hour. Only Date is faked, and it moves on, so
// timers and waits run as they do. A test that fakes timers itself, or
// returns to real ones, gets the pinned clock back for the next.
const midday = new Date(2026, 10, 27, 12, 0, 0);
function pinClock() {
  vi.useFakeTimers({ toFake: ['Date'], shouldAdvanceTime: true });
  vi.setSystemTime(midday);
}

beforeAll(async () => {
  pinClock();
  server.listen({ onUnhandledFrame: 'error' });
  countRequests();
  await initI18n(['en']);
  // Tests switch languages at once, as the app does once a language loaded.
  await Promise.all(languages.map((lng) => loadLanguage(lng, true)));
  await preloadSlots();
  await loadEditor();
  await loadMarkdown();
  // The mocks seeded on import, under the real clock.
  await resetMocks();
});
beforeEach(pinClock);
// What a page sends as it goes (a draft saved when the composer unmounts)
// lands before the mocks are reset, not in the next test, where it would
// bring a draft back into a fresh composer. Counted as fetch is called:
// the mocks see a request only some promises later. A test that leaves a
// request hanging fails here.
const inFlight = new Set<Promise<Response>>();
function countRequests() {
  const mocked = globalThis.fetch;
  globalThis.fetch = (...request) => {
    const response = mocked(...request);
    inFlight.add(response);
    const done = () => inFlight.delete(response);
    response.then(done, done);
    return response;
  };
}
afterEach(async () => {
  cleanup();
  // The unmount's save starts once its promises have run.
  await new Promise((resolve) => setImmediate(resolve));
  try {
    await waitFor(() => {
      expect(inFlight.size, 'requests still open after the test').toBe(0);
    });
  } finally {
    inFlight.clear();
    dismissToast();
    // What the app keeps outside React and the mocks, and what a test
    // changed of the page: a worker runs file after file on the same
    // modules and the same window (vite.config.ts, isolate).
    resetChime();
    resetNotAsked();
    resetTyping();
    resetWatching();
    endAccount();
    resetKept();
    resetComposerRequests();
    resetSealedChannels();
    forgetEngines();
    resetRealtimeStatus();
    updateStore.set(null);
    onlineManager.setOnline(true);
    vi.unstubAllEnvs();
    vi.unstubAllGlobals();
    localStorage.clear();
    sessionStorage.clear();
    window.history.replaceState(null, '', '/');
    if (i18next.language !== 'en') await i18next.changeLanguage('en');
    server.resetHandlers();
    pinClock();
    await resetMocks();
  }
});
afterAll(() => {
  server.close();
});
