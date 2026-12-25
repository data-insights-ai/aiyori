// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// How a sealed document shows, loaded only in an encrypted conversation: it
// brings the text's schema along, which a plain one does not need.
import { lazy } from 'react';

export const SealedCard = lazy(() =>
  import('./sealedShown').then((m) => ({ default: m.SealedCard })),
);
export const SealedRow = lazy(() =>
  import('./sealedShown').then((m) => ({ default: m.SealedRow })),
);
