// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Assistant templates (ADR 0039): their part of the mock server. The
// gallery, the parameter form and the applied templates follow.
import type { FeatureManifest } from '../slots';

export const templates = {
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;
