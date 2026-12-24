// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Documents people of a conversation write together: their page, their
// card under the message each came with, the conversation's list of them,
// and the workspace's policy. None in an end-to-end encrypted one.
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { adminRoute, signedInRoute } from '../../app/baseRoutes';
import type { FeatureManifest } from '../slots';
import { documentSearch } from './page/documentSearch';
import { documentEventKeys } from './realtime';

const documentRoute = createRoute({
  getParentRoute: () => signedInRoute,
  path: '/channels/$channelId/documents/$documentId',
  validateSearch: documentSearch,
  staticData: { fillsPage: true },
  component: lazyRouteComponent(() => import('./page/DocumentPage'), 'DocumentPage'),
});

const policyRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: 'documents',
  component: lazyRouteComponent(() => import('./policy/DocumentPolicy'), 'DocumentPolicy'),
});

export const documents = {
  routes: [documentRoute],
  admin: [{ group: 'organization', label: 'documents.plural', route: policyRoute }],
  channelTabs: [
    {
      id: 'documents',
      label: 'documents.plural',
      shown: (channel) => !channel.encrypted,
      Tab: lazyRouteComponent(() => import('./channel/ChannelDocuments'), 'ChannelDocumentsTab'),
    },
  ],
  channelMenu: [
    {
      Part: lazyRouteComponent(
        () => import('./channel/ChannelDocumentItem'),
        'ChannelDocumentItem',
      ),
    },
  ],
  // Shows nothing: it leads a new member to the channel's document.
  channelNotices: [lazyRouteComponent(() => import('./channel/FirstLook'), 'FirstLook')],
  messageParts: [
    {
      place: 'extras',
      Part: lazyRouteComponent(() => import('./channel/DocumentCard'), 'DocumentCard'),
    },
    {
      place: 'lead',
      Part: lazyRouteComponent(() => import('./comments/CommentWords'), 'CommentWords'),
    },
  ],
  // The edits automation suggests, in Waiting for you.
  proposals: [
    {
      kind: 'documentEdit',
      Part: lazyRouteComponent(() => import('./automation/DocumentEditItem'), 'DocumentEditItem'),
    },
  ],
  composerActions: [() => import('./channel/composerAction').then((m) => m.documentAction)],
  realtime: { keys: documentEventKeys },
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;
