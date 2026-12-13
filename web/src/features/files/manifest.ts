// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Attachments in the app: a message's files.
import { lazyRouteComponent } from '@tanstack/react-router';

import type { FeatureManifest } from '../slots';

export const files = {
  messageParts: [
    {
      place: 'extras',
      Part: lazyRouteComponent(() => import('./AttachmentList'), 'MessageAttachments'),
    },
  ],
  composerActions: [() => import('./composerAction').then((m) => m.attachmentsAction)],
  sealedComposerActions: [() => import('./composerAction').then((m) => m.sealedAttachmentsAction)],
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;
