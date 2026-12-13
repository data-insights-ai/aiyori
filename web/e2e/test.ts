// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { test as base, expect } from '@playwright/test';

import quarantine from './quarantine.json' with { type: 'json' };

const quarantined: { test: string; since: string; reason: string }[] = quarantine.tests;

/** Playwright's test, whose page fails the test on an error the app logs
 * to the browser's console, a response that is not 2xx (the browser logs
 * it) or an uncaught exception: each is a bug in the app. A spec that
 * provokes a refusal on purpose names its URL in `failingRequests`
 * (`test.use`), one that breaks a part on purpose the error the part's
 * boundary reports in `failingParts`, and the specs check what the
 * person sees of it. A test on the quarantine list (quarantine.json) is
 * skipped, with its day and reason in the report. */
export const test = base.extend<{
  failingRequests: RegExp[];
  failingParts: RegExp[];
  quarantined: undefined;
}>({
  failingRequests: [[], { option: true }],
  failingParts: [[], { option: true }],
  quarantined: [
    async ({}, provide, testInfo) => {
      const held = quarantined.find((entry) => entry.test === testInfo.titlePath.join(' › '));
      testInfo.skip(held !== undefined, held && `quarantined since ${held.since}: ${held.reason}`);
      await provide(undefined);
    },
    { auto: true },
  ],
  page: async ({ page, failingRequests, failingParts }, provide) => {
    const errors: string[] = [];
    page.on('console', (message) => {
      if (message.type() !== 'error') return;
      const { url } = message.location();
      if (
        message.text().startsWith('Failed to load resource') &&
        failingRequests.some((expected) => expected.test(url))
      )
        return;
      if (failingParts.some((expected) => expected.test(message.text()))) return;
      errors.push(`${message.text()} (${url})`);
    });
    page.on('pageerror', (error) => {
      errors.push(error.message);
    });
    // An error event without an exception (a ResizeObserver loop) reaches
    // neither, nor does what the page's Content-Security-Policy refused
    // (the builds under the served policy, the `pwa` and `policy`
    // projects); the page logs both.
    await page.addInitScript(() => {
      window.addEventListener('error', (event) => {
        if (event.error === null) console.error(event.message);
      });
      document.addEventListener('securitypolicyviolation', (event) => {
        console.error(`policy violation: ${event.violatedDirective} (${event.blockedURI})`);
      });
    });
    await provide(page);
    expect(errors, 'errors in the browser console').toEqual([]);
  },
});

export { expect };
