// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// End-to-end encrypted channels in the app (docs/adr/0006): the keys, the
// devices, and each encrypted channel's group, kept in step by the crypto
// worker; sealing chat's messages and files, the channel's mark and tab,
// the settings section, their events and their part of the mock server.
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { settingsRoute } from '../../app/baseRoutes';
import type { FeatureManifest, Sealing } from '../slots';
import { encryptionEventKeys } from './realtime';
import { knownSealed, markSealed, openSealed, sealedNow } from './sealedChannels';

const settings = createRoute({
  getParentRoute: () => settingsRoute,
  path: 'encryption',
  component: lazyRouteComponent(
    () => import('./settings/EncryptionSettings'),
    'EncryptionSettings',
  ),
});

// The crypto comes in its own chunk, loaded when a part needs it; whether
// a channel is encrypted is read from the store alone, at once, as every
// channel asks it.
const sealing: Sealing = {
  openSealed,
  knownSealed,
  sealedNow,
  markSealed,
  post: (channelId, body) => import('./sealing').then((m) => m.post(channelId, body)),
  upload: (channelId, file, send) =>
    import('./sealing').then((m) => m.upload(channelId, file, send)),
  forget: (uploadId) => {
    void import('./sealing').then((m) => {
      m.forget(uploadId);
    });
  },
  Body: lazyRouteComponent(() => import('./channel/SealedBody'), 'SealedBody'),
  Gate: lazyRouteComponent(() => import('./channel/SealedGate'), 'SealedGate'),
};

export const encryption = {
  settings: [{ group: 'security', label: 'sections.settings.encryption', route: settings }],
  channelHeader: [
    {
      place: 'marks',
      Part: lazyRouteComponent(() => import('./channel/LockMark'), 'LockMark'),
    },
  ],
  channelTabs: [
    {
      id: 'encryption',
      label: 'encryption.tab.title',
      shown: (channel) => channel.encrypted && channel.role !== undefined,
      Tab: lazyRouteComponent(() => import('./channel/EncryptionTab'), 'EncryptionTab'),
    },
  ],
  sealing: [sealing],
  background: [
    lazyRouteComponent(() => import('./storeWatch'), 'StoreWatch'),
    lazyRouteComponent(() => import('./polls/BallotSender'), 'BallotSender'),
  ],
  realtime: { keys: encryptionEventKeys },
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;
