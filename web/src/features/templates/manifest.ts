// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Assistant templates (ADR 0039): their part of the mock server and the
// realtime events of applied templates. The gallery, the parameter form
// and the applied templates' page follow.
import type { FeatureManifest } from '../slots';
import { templateEventKeys } from './realtime';

export const templates = {
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
  realtime: { keys: templateEventKeys },
} satisfies FeatureManifest;
