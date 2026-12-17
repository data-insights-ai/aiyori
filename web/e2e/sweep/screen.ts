// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Page } from '@playwright/test';

/** The ids a screen's path needs, read from the mocks once a page is up. */
export interface Ids {
  general: string;
  engineering: string;
  company: string;
  /** #agents-at-work, with an outside agent's and an assistant's answers. */
  agents: string;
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
}
