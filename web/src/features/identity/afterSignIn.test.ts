// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  afterSignIn,
  forgetAfterSignIn,
  leavingOnPurpose,
  rememberAfterSignIn,
} from './afterSignIn';

beforeEach(() => {
  forgetAfterSignIn();
});

const query =
  '/connect?response_type=code&client_id=https%3A%2F%2Fdesk.example.org%2Fmeta&state=a%2Bb%20c&scope=chat%3Aread';

test('the authorization endpoint comes back after sign-in with its query unchanged', () => {
  rememberAfterSignIn(query);
  expect(afterSignIn()).toBe(query);
});

test("a request's consent page comes back after sign-in", () => {
  const page = '/connect/0193a5d0-0000-7000-a300-000000000001';
  rememberAfterSignIn(page);
  expect(afterSignIn()).toBe(page);
});

test.each([
  '/settings/devices',
  '/channels/0193a5d0-0000-7000-9000-000000000006?thread=x',
  '/a b'.replace(' ', '%20'),
])('%s, a page of the app, comes back after sign-in', (path) => {
  rememberAfterSignIn(path);
  expect(afterSignIn()).toBe(path);
});

test('a page left by signing out is not kept, the next one is', () => {
  leavingOnPurpose();
  rememberAfterSignIn('/settings/devices');
  expect(afterSignIn()).toBe('/');
  forgetAfterSignIn();
  rememberAfterSignIn('/settings/devices');
  expect(afterSignIn()).toBe('/settings/devices');
});

test('a page someone was signed out of is theirs: another person starts at home', () => {
  rememberAfterSignIn('/channels/private', 'ada');
  expect(afterSignIn('bob')).toBe('/');
  expect(afterSignIn('ada')).toBe('/channels/private');
  // Asked for before anyone was known, it is anyone's.
  rememberAfterSignIn('/connect?x=1');
  expect(afterSignIn('bob')).toBe('/connect?x=1');
});

test.each(['/sign-in', '/join'])('%s, a page before sign-in, leaves the kept page', (path) => {
  rememberAfterSignIn(query);
  rememberAfterSignIn(path);
  expect(afterSignIn()).toBe(query);
});

test('it stays kept until the page opened, then sign-in goes home', () => {
  rememberAfterSignIn(query);
  expect(afterSignIn()).toBe(query);
  expect(afterSignIn()).toBe(query);
  forgetAfterSignIn();
  expect(afterSignIn()).toBe('/');
});

test.each([
  ['another origin', 'https://evil.example/connect?client_id=desk'],
  ['a protocol-relative address', '//evil.example/connect?client_id=desk'],
  ['a script address', 'javascript:alert(1)//connect?x'],
  ['an address the browser reads as another host', '/\\\\evil.example'],
  ['a host after a line break', '/\n/evil.example'],
  ['a path that climbs', '/connect/../settings'],
  ['the sign-in page itself', '/sign-in?signOn=failed'],
  ['an invitation', '/join'],
  ['a file of the server', '/api/v1/me'],
  ['a fragment', '/connect?x=1#/settings'],
  ['a query longer than any client sends', `/connect?${'a'.repeat(5001)}`],
])('%s is not kept: sign-in goes home', (_, path) => {
  rememberAfterSignIn(path);
  expect(afterSignIn()).toBe('/');
});

test('a page someone else wrote into the storage is not followed', () => {
  sessionStorage.setItem('aiyori.afterSignIn', '//evil.example/connect?x');
  expect(afterSignIn()).toBe('/');
});
