// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, type Page } from '@playwright/test';

import { german as de } from './texts';

/** The ids a screen's path needs, read from the mocks once a page is up. */
export interface Ids {
  general: string;
  engineering: string;
  company: string;
  /** #agents-at-work, with an outside agent's and an assistant's answers. */
  agents: string;
  /** #team-polls, with a poll in each mode. */
  polls: string;
  releaseRoot: string;
  bob: string;
}

/** One screen of the sweep: a route, and what opens a dialog on it. */
export interface Screen {
  name: string;
  path: (ids: Ids) => string;
  signedOut?: boolean;
  /** Waits until the page shows what it is about; by default its h1. */
  ready?: (page: Page) => Promise<void>;
  open?: (page: Page) => Promise<void>;
  /** Brings what the screen is about into view at each width, before its
   * shot, such as a part further down a dialog: a new width lays the
   * page out anew. */
  shown?: (page: Page) => Promise<void>;
}

export const channel = (ids: Ids) => `/channels/${ids.engineering}`;

export const feed = (page: Page) => page.getByRole('feed', { name: de('Messages') });

export const feedReady = async (page: Page) => {
  await expect(feed(page).getByRole('article').first()).toBeVisible();
};
