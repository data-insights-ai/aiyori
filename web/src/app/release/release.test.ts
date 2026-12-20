// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  forgetReload,
  incompatible,
  noteReload,
  outdated,
  reloadTried,
  serverOlder,
} from './release';

test('a local build is never behind the server it runs against', () => {
  expect(outdated('v0.2.0', 'dev')).toBe(false);
  expect(outdated('v0.2.0', 'v0.2.0')).toBe(false);
  expect(outdated('v0.2.0', 'v0.1.9')).toBe(true);
});

test('a breaking release requires the reload: in 0.x the minor, from 1.0 the major', () => {
  expect(incompatible('v0.2.0', 'v0.1.9')).toBe(true);
  expect(incompatible('v1.0.0', 'v0.9.3')).toBe(true);
  expect(incompatible('v2.0.0', 'v1.4.0')).toBe(true);
  expect(incompatible('v0.1.10', 'v0.1.9')).toBe(false);
  expect(incompatible('v1.5.0', 'v1.4.2')).toBe(false);
  expect(incompatible('0.2.0', 'v0.2.1-rc.1')).toBe(false);
});

test('a server rolled back to an older minor requires the reload as well', () => {
  expect(incompatible('v0.1.34', 'v0.2.0')).toBe(true);
  expect(incompatible('v0.2.0', 'v0.2.3')).toBe(false);
});

test('a version that is no release never requires the reload', () => {
  expect(incompatible('v0.2.0', 'dev')).toBe(false);
  expect(incompatible('mock', 'v0.1.9')).toBe(false);
  expect(incompatible('v0.2', 'v0.1.9')).toBe(false);
  expect(incompatible('', '')).toBe(false);
});

test('a server older than the page is told apart from a newer one', () => {
  expect(serverOlder('v0.1.34', 'v0.2.0')).toBe(true);
  expect(serverOlder('v0.2.0', 'v0.2.1')).toBe(true);
  expect(serverOlder('v0.2.0', 'v0.1.34')).toBe(false);
  expect(serverOlder('v0.2.0', 'v0.2.0')).toBe(false);
  expect(serverOlder('mock', 'v0.2.0')).toBe(false);
});

test('a pre-release comes before its release and after the release before, betas before candidates', () => {
  expect(serverOlder('v0.5.0-beta.1', 'v0.5.0-beta.2')).toBe(true);
  expect(serverOlder('v0.5.0-beta.10', 'v0.5.0-rc.1')).toBe(true);
  expect(serverOlder('v0.4.7', 'v0.5.0-beta.1')).toBe(true);
  expect(serverOlder('v0.5.0-rc.1', 'v0.5.0-beta.2')).toBe(false);
  expect(serverOlder('v0.5.0', 'v0.5.0-beta.2')).toBe(false);
  expect(serverOlder('v0.5.0-rc.2', 'v0.5.0')).toBe(true);
  expect(serverOlder('v0.5.0-rc.1', 'v0.5.0-rc.2')).toBe(true);
  expect(serverOlder('v0.5.0-rc.2', 'v0.5.0-rc.10')).toBe(true);
  expect(serverOlder('v0.4.7', 'v0.5.0-rc.1')).toBe(true);
  expect(serverOlder('v0.5.0', 'v0.5.0-rc.2')).toBe(false);
  expect(serverOlder('v0.5.0-rc.1', 'v0.5.0-rc.1')).toBe(false);
  // A candidate of a new minor needs the reload a release of it needs;
  // the release over its candidate does not.
  expect(incompatible('v0.5.0-rc.1', 'v0.4.7')).toBe(true);
  expect(incompatible('v0.5.0', 'v0.5.0-rc.2')).toBe(false);
});

test('a required reload is remembered for its server and build only', () => {
  forgetReload();
  expect(reloadTried('v0.2.0', 'v0.1.9')).toBe(false);
  noteReload('v0.2.0', 'v0.1.9');
  expect(reloadTried('v0.2.0', 'v0.1.9')).toBe(true);
  expect(reloadTried('v0.2.1', 'v0.1.9')).toBe(false);
  forgetReload();
  expect(reloadTried('v0.2.0', 'v0.1.9')).toBe(false);
});
