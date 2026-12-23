// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Documents people of a conversation write together.
import type { FeatureManifest } from '../slots';
import { documentEventKeys } from './realtime';

export const documents = {
  realtime: { keys: documentEventKeys },
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;
