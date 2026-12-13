// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// What the app knows of the device it runs on, in one place: a wrapper
// (a store app) would answer these questions here instead.

/** What the browser tells of itself, the input to the questions below. */
export interface Device {
  userAgent: string;
  /** `navigator.platform`: iPadOS's Safari says "MacIntel". */
  platform: string;
  maxTouchPoints: number;
  /** `navigator.standalone`, which only Apple's mobile Safari has. */
  standalone: boolean | undefined;
  /** Whether `(display-mode: standalone)` matches. */
  displayStandalone: boolean;
}

/** The device this page runs on. */
function currentDevice(): Device {
  const nav = navigator as Navigator & { standalone?: boolean };
  return {
    userAgent: nav.userAgent,
    platform: nav.platform,
    maxTouchPoints: nav.maxTouchPoints,
    standalone: nav.standalone,
    displayStandalone: window.matchMedia('(display-mode: standalone)').matches,
  };
}

/** iPhone, iPod or iPad; an iPad's Safari reports itself as a Mac, which
 * has no touch screen. */
function appleMobile(d: Device): boolean {
  return (
    /iPhone|iPad|iPod/.test(d.userAgent) || (d.platform === 'MacIntel' && d.maxTouchPoints > 1)
  );
}

/** Safari itself, not another browser's shell around WebKit. */
function safari(d: Device): boolean {
  return /Safari\//.test(d.userAgent) && !/CriOS|FxiOS|EdgiOS|OPiOS|GSA\//.test(d.userAgent);
}

/** Whether Aiyori runs as the app added to the home screen. */
function installed(d: Device): boolean {
  return d.displayStandalone || d.standalone === true;
}

/** iOS and iPadOS deliver web push only to a web app opened from the Home
 * Screen: true in Safari there while Aiyori is not added. */
export function pushNeedsHomeScreen(d: Device = currentDevice()): boolean {
  return appleMobile(d) && safari(d) && !installed(d);
}

/** The Home Screen app on iPhone and iPad, which has no browser gesture to
 * go back: the app gives it one (swipeBack.ts). Android's system back
 * works in an installed app. */
export function needsSwipeBack(d: Device = currentDevice()): boolean {
  return appleMobile(d) && installed(d);
}

/** Chrome and the other Chromium browsers on a Mac show a web
 * notification, a push's too, without sound, so the open tab plays it
 * (alertPlan.ts). */
export function pushShowsSilently(d: Device = currentDevice()): boolean {
  return /Macintosh/.test(d.userAgent) && !appleMobile(d) && /Chrome\//.test(d.userAgent);
}

// Edge and Opera name Chrome in their user agent, Chrome names Safari:
// the more particular names come first.
const browsers: [RegExp, string][] = [
  [/Firefox\/|FxiOS\//, 'Firefox'],
  [/Edg(e|A|iOS)?\//, 'Edge'],
  [/OPR\//, 'Opera'],
  [/Chrome\/|CriOS\//, 'Chrome'],
  [/Safari\//, 'Safari'],
];
// An iPhone's and iPad's say "like Mac OS X", Android's "Linux".
const systems: [RegExp, string][] = [
  [/iPhone|iPod/, 'iPhone'],
  [/iPad/, 'iPad'],
  [/Android/, 'Android'],
  [/Mac OS X/, 'macOS'],
  [/Windows/, 'Windows'],
  [/CrOS/, 'ChromeOS'],
  [/Linux/, 'Linux'],
];

/** The browser and system a user agent names, such as Chrome and macOS:
 * a session's or passkey's device; each undefined when unknown, for the
 * caller to name in the reader's language. */
export function browserOf(userAgent: string): {
  browser: string | undefined;
  system: string | undefined;
} {
  return {
    browser: browsers.find(([re]) => re.test(userAgent))?.[1],
    system: systems.find(([re]) => re.test(userAgent))?.[1],
  };
}
