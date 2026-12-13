---
name: change-web
description: Add or change a page, dialog, control or text of Aiyori's web app (web/), with its feature folder, design-system components, texts in en/de/es, mocks, tests and a visual check. Use for any change under web/src that is not only a mock of a new API operation.
---

# Change the web app

`docs/explanation/frontend.md` holds the rules; read the sections this
change touches (Features, Design system, Page patterns, Texts,
Accessibility). What applies to the change:

1. **Where.** The feature folder of the Go module it belongs to,
   `web/src/features/<feature>/`, or a sub-feature folder with its own
   `index.ts` for a new domain. A page or part plugs in through the
   feature's `manifest.ts`; the slots are the commented fields of
   `FeatureManifest` in `src/features/slots/index.ts`. Other features
   are reached only through their `index.ts` (dependency-cruiser).
2. **Data.** Server data through TanStack Query and the typed client
   (`src/api/`). An operation the page needs and the API lacks is added
   first (`add-endpoint`): AI first. Live updates come from the feature's
   `realtime.ts` (`add-realtime-event`), never polling.
3. **Components.** The design system's component and tokens first
   (`@data-insights-ai/ui`); a page follows `src/ui/` patterns. A missing
   component is an issue in the design system's repository
   (https://github.com/data-insights-ai/storybook/issues) and a comment
   at the workaround naming it. Styles go into the feature's own
   stylesheet, not `src/app/styles.css`.
4. **Texts.** Every visible text is a key in
   `src/i18n/locales/{en,de,es}.json`, German and Spanish formal. Keep
   keys under the feature's name so parallel branches merge cleanly.
5. **Mocks.** The feature's `mocks/` serve what the page reads, so
   `make dev` shows it without a backend.
6. **Tests.** A Vitest test beside the component for its behaviour
   (Testing Library, by role and name). A new page or dialog gets its line
   in `e2e/sweep/screens.ts`; a new user action gets its e2e helper
   (frontend.md, End-to-end tests).
7. **Look at it.** `make dev`, or `make web-sweep` for screenshots of
   every screen in `web/screenshots/`; the four-viewport visual check is
   the review's (`review-change`).

## Done when

`make lint test` passes.
