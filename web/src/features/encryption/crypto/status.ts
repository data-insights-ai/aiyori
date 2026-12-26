// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Where a person and this device stand with encryption, as the page shows
// it.
import type { Person } from './trust';

/** Whether the device's backup takes what it opens: full (the person's
 * backup holds all it may) or stale (another device renewed the backup
 * key; the person opens the backup again on this device). */
export type BackupState = 'ok' | 'full' | 'stale';

/** What removing this device came to: it holds no keys, the server took
 * its revocation, or it was not revoked. */
export type Removal = 'none' | 'revoked' | 'notRevoked';

/** Where the person and this device stand. */
export interface Status {
  /** The person set up keys (on any device). */
  keys: boolean;
  /** This device is enrolled and can join encrypted channels. */
  device: boolean;
  /** People whose identity key changed since this device first saw it,
   * with the new key's fingerprint to compare with them. */
  changed: { userId: string; fingerprint: string }[];
  /** People this device knows the identity key of, compared or not. */
  people: Person[];
  backup: BackupState;
}
