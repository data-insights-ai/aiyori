// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import AxeBuilder from '@axe-core/playwright';
import { expect, type Page } from '@playwright/test';

/** Gives the page a platform authenticator that holds passkeys and always
 * verifies: Chromium's virtual one, or in WebKit, which has none, a
 * stand-in for the browser's dialog whose credential the mock takes. */
async function addAuthenticator(page: Page) {
  if (page.context().browser()?.browserType().name() === 'webkit') {
    await page.addInitScript(() => {
      const credential = () => {
        const made = Object.create(PublicKeyCredential.prototype) as PublicKeyCredential;
        Object.defineProperty(made, 'toJSON', {
          value: () => ({ id: 'webkit', type: 'public-key' }),
        });
        return Promise.resolve(made);
      };
      Object.assign(CredentialsContainer.prototype, { create: credential, get: credential });
      // Playwright's WebKit lacks the JSON parsers Safari has; the stand-in
      // takes the options as they are.
      const asIs = (options: unknown) => options;
      Object.assign(PublicKeyCredential, {
        parseCreationOptionsFromJSON: asIs,
        parseRequestOptionsFromJSON: asIs,
      });
    });
    return;
  }
  const cdp = await page.context().newCDPSession(page);
  await cdp.send('WebAuthn.enable');
  await cdp.send('WebAuthn.addVirtualAuthenticator', {
    options: {
      protocol: 'ctap2',
      transport: 'internal',
      hasResidentKey: true,
      hasUserVerification: true,
      isUserVerified: true,
      automaticPresenceSimulation: true,
      // The key backup of encrypted channels evaluates the passkey's PRF.
      hasPrf: true,
    },
  });
}

/** Joins with the mock invitation (src/features/identity/mocks/identity.ts), a
 * member's or `mock-guest-invite`, and lands on the start page. */
export async function join(
  page: Page,
  name: string,
  labels = { name: 'Your name', action: 'Create passkey and join' },
  invite = 'mock-invite',
) {
  await addAuthenticator(page);
  await page.goto(`/join#${invite}`);
  await page.getByLabel(labels.name).fill(name);
  await page.getByRole('button', { name: labels.action }).click();
}

export async function expectAccessible(page: Page) {
  // A dialog that is still fading in would be measured at part opacity; with
  // reduced motion the design system drops its transitions, so axe sees the
  // final colours at once.
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await feedsSettled(page);
  const results = await new AxeBuilder({ page })
    .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'])
    .analyze();
  expect(results.violations).toEqual([]);
}

/** Waits until no message of a feed has changed its size for three
 * frames. The feed measures a row in the frame after it resized
 * (useMessageFeed), so for that frame a grown row lies over the next one,
 * and axe would measure a target its neighbour covers. */
async function feedsSettled(page: Page) {
  await page.evaluate(
    () =>
      new Promise<void>((settled) => {
        let still = 0;
        const rows = new ResizeObserver(() => {
          still = 0;
        });
        for (const row of document.querySelectorAll('[role=feed] article')) rows.observe(row);
        const frame = () => {
          still += 1;
          if (still < 3) {
            requestAnimationFrame(frame);
            return;
          }
          rows.disconnect();
          settled();
        };
        requestAnimationFrame(frame);
      }),
  );
}
