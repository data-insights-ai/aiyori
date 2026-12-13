// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useRenewPush } from './useRenewPush';

/** Keeps this browser's push subscription fresh and opens the page of an
 * alert the person opened, while the signed-in frame is up (slot
 * background); it shows nothing. */
export function KeepPush() {
  useRenewPush();
  return null;
}
