// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { afterSignIn, forgetAfterSignIn, rememberAfterSignIn } from './afterSignIn';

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
  ['a page that is not the consent page', '/settings'],
  ['a path that only starts like it', '/connected?x=1'],
  ['the consent page without a query', '/connect'],
  ['a request id that is not one', '/connect/../settings'],
  ['a fragment', '/connect?x=1#/settings'],
  ['a query longer than any client sends', `/connect?${'a'.repeat(4097)}`],
])('%s is not kept: sign-in goes home', (_, path) => {
  rememberAfterSignIn(path);
  expect(afterSignIn()).toBe('/');
});

test('a page someone else wrote into the storage is not followed', () => {
  sessionStorage.setItem('aiyori.afterSignIn', '//evil.example/connect?x');
  expect(afterSignIn()).toBe('/');
});
