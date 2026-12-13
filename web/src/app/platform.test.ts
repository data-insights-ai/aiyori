// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  type Device,
  browserOf,
  needsSwipeBack,
  pushNeedsHomeScreen,
  pushShowsSilently,
} from './platform';
import { isBackSwipe } from './phone/swipeBack';

const safariUA = (device: string) =>
  `Mozilla/5.0 (${device}) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1`;

const iphone: Device = {
  userAgent: safariUA('iPhone; CPU iPhone OS 18_0 like Mac OS X'),
  platform: 'iPhone',
  maxTouchPoints: 5,
  standalone: false,
  displayStandalone: false,
};

// iPadOS's Safari asks for the desktop site: it says it is a Mac.
const ipad: Device = {
  userAgent:
    'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15',
  platform: 'MacIntel',
  maxTouchPoints: 5,
  standalone: false,
  displayStandalone: false,
};

test('Safari on iPhone and iPad needs the Home Screen for push', () => {
  expect(pushNeedsHomeScreen(iphone)).toBe(true);
  expect(pushNeedsHomeScreen(ipad)).toBe(true);
});

test('the app opened from the Home Screen does not', () => {
  expect(pushNeedsHomeScreen({ ...iphone, standalone: true })).toBe(false);
  expect(pushNeedsHomeScreen({ ...ipad, displayStandalone: true })).toBe(false);
});

test('a Mac, other browsers on iOS and other platforms do not', () => {
  expect(pushNeedsHomeScreen({ ...ipad, maxTouchPoints: 0, standalone: undefined })).toBe(false);
  expect(
    pushNeedsHomeScreen({
      ...iphone,
      userAgent: iphone.userAgent.replace('Version/18.0', 'CriOS/130.0'),
    }),
  ).toBe(false);
  expect(
    pushNeedsHomeScreen({
      userAgent:
        'Mozilla/5.0 (Linux; Android 15) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Mobile Safari/537.36',
      platform: 'Linux armv8l',
      maxTouchPoints: 5,
      standalone: undefined,
      displayStandalone: false,
    }),
  ).toBe(false);
});

test('the Home Screen app on iPhone and iPad gets a swipe back; Safari and Android have their own', () => {
  expect(needsSwipeBack({ ...iphone, standalone: true })).toBe(true);
  expect(needsSwipeBack({ ...ipad, displayStandalone: true })).toBe(true);
  expect(needsSwipeBack(iphone)).toBe(false);
  expect(
    needsSwipeBack({
      userAgent: 'Mozilla/5.0 (Linux; Android 15) Chrome/130.0 Mobile Safari/537.36',
      platform: 'Linux armv8l',
      maxTouchPoints: 5,
      standalone: undefined,
      displayStandalone: true,
    }),
  ).toBe(false);
});

test('a swipe back starts at the left edge and goes right more than down', () => {
  expect(isBackSwipe({ x: 10, y: 300 }, { x: 120, y: 320 })).toBe(true);
  expect(isBackSwipe({ x: 60, y: 300 }, { x: 200, y: 300 })).toBe(false);
  expect(isBackSwipe({ x: 10, y: 300 }, { x: 60, y: 300 })).toBe(false);
  expect(isBackSwipe({ x: 10, y: 300 }, { x: 110, y: 420 })).toBe(false);
});

test('Chrome on a Mac shows push silently; Safari, an iPad and Chrome elsewhere do not', () => {
  const chromeMac: Device = {
    ...ipad,
    userAgent:
      'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36',
    maxTouchPoints: 0,
  };
  expect(pushShowsSilently(chromeMac)).toBe(true);
  expect(pushShowsSilently({ ...ipad, maxTouchPoints: 0 })).toBe(false);
  expect(pushShowsSilently(ipad)).toBe(false);
  expect(
    pushShowsSilently({
      ...chromeMac,
      userAgent: chromeMac.userAgent.replace(
        'Macintosh; Intel Mac OS X 10_15_7',
        'Windows NT 10.0; Win64; x64',
      ),
      platform: 'Win32',
    }),
  ).toBe(false);
});

test('a user agent names its browser and system', () => {
  expect(
    browserOf(
      'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36',
    ),
  ).toEqual({ browser: 'Chrome', system: 'macOS' });
  expect(
    browserOf(
      'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1',
    ),
  ).toEqual({ browser: 'Safari', system: 'iPhone' });
  expect(
    browserOf(
      'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36 Edg/130.0.0.0',
    ),
  ).toEqual({ browser: 'Edge', system: 'Windows' });
  expect(
    browserOf(
      'Mozilla/5.0 (Linux; Android 14) AppleWebKit/537.36 Chrome/130.0 Mobile Safari/537.36',
    ),
  ).toEqual({ browser: 'Chrome', system: 'Android' });
  expect(browserOf('curl/8.0')).toEqual({ browser: undefined, system: undefined });
});
