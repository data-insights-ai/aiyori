// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Custom emoji in the app: their section of the settings, the emoji
// themselves in messages, reactions and the picker, and their events.
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { settingsRoute } from '../../app/baseRoutes';
import type { FeatureManifest } from '../slots';
import { workspaceEmoji } from './customEmoji';
import { emojiEventKeys } from './realtime';

const emojiRoute = createRoute({
  getParentRoute: () => settingsRoute,
  path: 'emoji',
  component: lazyRouteComponent(() => import('./CustomEmojiPage'), 'CustomEmojiPage'),
});

export const emoji = {
  settings: [{ group: 'workspace', label: 'sections.settings.emoji', route: emojiRoute }],
  customEmoji: [
    {
      emoji: workspaceEmoji,
      Image: lazyRouteComponent(() => import('./CustomEmojiImage'), 'CustomEmojiImage'),
    },
  ],
  realtime: { keys: emojiEventKeys },
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;
