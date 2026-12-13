// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

/** The documentation's start page, in English whatever the app's language.
 * The web image serves the site at /docs/ (deploy/web/Caddyfile). It is a
 * site of its own, not a route of the app, so it opens in a new tab:
 * leaving the app would end its realtime connection and abort uploads. */
export const docsStart = '/docs/';
