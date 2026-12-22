// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Assistant templates (docs/explanation/templates.md): Settings → AI → Templates with the
// gallery, a template's form beside its preview, and the applied
// templates; their part of the mock server and their realtime events.
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { settingsRoute } from '../../app/baseRoutes';
import type { FeatureManifest } from '../slots';
import { templateEventKeys } from './realtime';

// Created apart from the manifest: inside it the manifest's type would
// widen the route's and with it the router's search types.
const templatesRoute = createRoute({
  getParentRoute: () => settingsRoute,
  path: 'ai/templates',
  component: lazyRouteComponent(() => import('./TemplatesPage'), 'TemplatesPage'),
});

export const templates = {
  settings: [
    {
      group: 'account',
      under: 'sections.ai',
      label: 'sections.templates',
      after: 'sections.aiBilling',
      route: templatesRoute,
    },
  ],
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
  realtime: { keys: templateEventKeys },
} satisfies FeatureManifest;
