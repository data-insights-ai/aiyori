// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Agents asked where they are no member (the invocations module, ADR 0040):
// its operations in the mock server. Its pages come with step 2 of the ADR.
import type { FeatureManifest } from '../slots';

export const invocations = {
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;
