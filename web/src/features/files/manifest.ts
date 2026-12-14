// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Attachments in the app: a message's files.
import { lazyRouteComponent } from '@tanstack/react-router';

import type { FeatureManifest } from '../slots';
import { filesEventKeys } from './realtime';

export const files = {
  messageParts: [
    {
      place: 'extras',
      Part: lazyRouteComponent(() => import('./AttachmentList'), 'MessageAttachments'),
    },
  ],
  realtime: { keys: filesEventKeys },
  composerActions: [() => import('./composer').then((m) => m.attachmentsAction)],
  sealedComposerActions: [() => import('./composer').then((m) => m.sealedAttachmentsAction)],
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;
