// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useEffect } from 'react';

import { onSignOut } from '../../identity';
import { endPush } from './endPush';
import { useRenewPush } from './useRenewPush';

/** Keeps this browser's push subscription fresh, ends it when the person
 * signs out, and opens the page of an
 * alert the person opened, while the signed-in frame is up (slot
 * background); it shows nothing. */
export function KeepPush() {
  useRenewPush();
  useEffect(() => onSignOut(endPush), []);
  return null;
}
