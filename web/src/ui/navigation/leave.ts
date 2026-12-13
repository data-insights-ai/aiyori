// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// A private-use scheme in reverse domain order, as a native app
// registers it (RFC 8252, 7.1), such as com.example.app.
const privateScheme = /^[a-z][a-z0-9+-]*(\.[a-z0-9+-]+)+:$/i;

/** Whether url is an address the browser may leave for: a web page, or
 * a native app's private-use scheme; never one that runs code or shows
 * content in the app's place (javascript:, data:, blob:, vbscript:). */
export function mayLeaveFor(url: string): boolean {
  let protocol: string;
  try {
    protocol = new URL(url).protocol;
  } catch {
    return false;
  }
  return protocol === 'https:' || protocol === 'http:' || privateScheme.test(protocol);
}

/** Leaves the app for another site: a sign-in at a provider or an
 * authorization server, or an MCP client the consent page sends the
 * browser back to, is a navigation, not a fetch. An address the server
 * handed over is checked here, so a wrong or hostile one throws instead
 * of running in the app's origin. Tests read it as a mock
 * (src/test/setup.ts), since jsdom cannot leave. */
export function leaveFor(url: string) {
  if (!mayLeaveFor(url)) throw new Error(`refused to leave for ${url.slice(0, 40)}`);
  window.location.assign(url);
}
