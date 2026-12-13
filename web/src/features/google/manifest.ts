// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A person's own Google in the app: the Google accounts they connect
// under Settings → Connectors (the built-in connector's panel), Drive
// and mail in the composer, Drive files' cards under messages, and
// "Reply in Gmail" under an answer that links the reader's mail; and
// Administration → Google Workspace.
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { adminRoute } from '../../app/baseRoutes';
import type { FeatureManifest } from '../slots';
import { googleEventKeys } from './realtime';

const workspaceRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: 'google-workspace',
  component: lazyRouteComponent(() => import('./workspace'), 'GoogleWorkspace'),
});

export const google = {
  builtinConnectors: [
    {
      // googleConnector (googleQueries.ts), which would bring the
      // connectors' parts into the first chunk.
      connector: 'google',
      Part: lazyRouteComponent(() => import('./accounts/GoogleAccounts'), 'GoogleAccounts'),
      ownApps: {
        guide: '/docs/how-to/use/own-google-app',
        intro: 'google.ownApps.intro',
        secretHint: 'google.ownApps.secretHint',
        allowedOn: 'google.ownApps.allowedOn',
      },
    },
  ],
  admin: [
    {
      group: 'records',
      label: 'google.workspace.title',
      route: workspaceRoute,
      after: 'integrations.command.title',
    },
  ],
  composerActions: [
    () => import('./drive/driveAction').then((m) => m.driveAction),
    () => import('./mymail/myMailAction').then((m) => m.myMailAction),
  ],
  messageParts: [
    {
      place: 'end',
      Part: lazyRouteComponent(() => import('./drive/DriveCards'), 'DriveCards'),
    },
    {
      place: 'extras',
      Part: lazyRouteComponent(() => import('./mymail/ReplyInGmail'), 'ReplyInGmail'),
    },
  ],
  realtime: { keys: googleEventKeys },
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;
