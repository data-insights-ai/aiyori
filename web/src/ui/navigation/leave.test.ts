// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { leaveFor, mayLeaveFor } from './leave';

// The setup mocks it for every other test, as jsdom cannot leave.
vi.unmock('./leave');

test.each([
  'https://desk.example.org/back?code=c&state=s',
  'http://127.0.0.1:53682/callback?code=c',
  'com.example.desk:/oauth/callback?code=c',
])('the browser may leave for %s', (url) => {
  expect(mayLeaveFor(url)).toBe(true);
});

test.each([
  'javascript:alert(document.cookie)',
  'JavaScript:alert(1)',
  'data:text/html,<script>alert(1)</script>',
  'blob:https://aiyori.example/0193a5d0-0000-7000-a300-000000000001',
  'vbscript:msgbox(1)',
  'desk:/callback',
  'file:///etc/passwd',
  '/relative/path',
  '',
])('the browser never leaves for %s', (url) => {
  expect(mayLeaveFor(url)).toBe(false);
  expect(() => {
    leaveFor(url);
  }).toThrow(/refused to leave/);
});
