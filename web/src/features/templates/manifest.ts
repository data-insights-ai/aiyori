// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Assistant templates (docs/explanation/templates.md): Settings → AI → Templates with the
// gallery, a template's form beside its preview, and the applied
// templates, the admins' policy, and saving an assistant as one on its page; their part of the mock server and their realtime events.
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { adminRoute, settingsRoute } from '../../app/baseRoutes';
import type { FeatureManifest } from '../slots';
import { templateEventKeys } from './realtime';
import { templatesSearch } from './search';

// Created apart from the manifest: inside it the manifest's type would
// widen the route's and with it the router's search types.
const templatesRoute = createRoute({
  getParentRoute: () => settingsRoute,
  path: 'ai/templates',
  validateSearch: templatesSearch,
  component: lazyRouteComponent(() => import('./TemplatesPage'), 'TemplatesPage'),
});

const policyRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: 'ai/templates',
  component: lazyRouteComponent(() => import('./policy'), 'TemplatePolicy'),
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
  // Administration → AI → Templates: who applies and writes them.
  admin: [
    {
      group: 'organization',
      under: 'sections.ai',
      label: 'sections.templates',
      after: 'sections.aiBilling',
      route: policyRoute,
    },
  ],
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
  assistantActions: [lazyRouteComponent(() => import('./written'), 'SaveAsTemplateLink')],
  realtime: { keys: templateEventKeys },
} satisfies FeatureManifest;
