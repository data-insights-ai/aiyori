// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The identity keys a person's devices pinned, shared through the key
// backup. Each device seals all its pins into a new entry on every change,
// after merging in the entries of the others. Merging goes person by
// person and ignores the order the server serves entries in, so a replayed
// older entry, or one of a device that had not seen a change yet, takes
// no accepted key back: accepting a changed key raises its count, and only
// a higher count replaces a pin. Two keys of one count are a conflict the
// person settles by comparing (the key warning), never one picked silently.
// The revocations a key made travel with it, merged as a union.

/** A person's pinned identity key. */
export interface PinRecord {
  key: string;
  /** The person compared the key's fingerprint. */
  verified: boolean;
  /** How often a changed key of the person was accepted: 0 for the first. */
  accepted: number;
  /** Signature keys of the person's devices this key revoked: never
   * trusted again under it, whatever a roster later leaves out. A new key
   * of the person starts without. */
  revoked?: string[];
}

/** Pins by user id. */
export type PinRecords = Record<string, PinRecord>;

/** Where the device's pins meet those of the person's other devices. */
export interface PinBackup {
  /** Every pins entry of the backup, in any order. */
  read: () => Promise<PinRecords[]>;
  write: (p: PinRecords) => Promise<void>;
}

/** No backup: a device on its own. */
export const noPinBackup: PinBackup = {
  read: () => Promise.resolve([]),
  write: () => Promise.resolve(),
};

/** Merges from into into, person by person; conflicts are the people
 * whose key in from differs at the same count (the other key). */
export function mergePins(
  into: PinRecords,
  from: PinRecords,
): { pins: PinRecords; conflicts: Record<string, string> } {
  const pins = { ...into };
  const conflicts: Record<string, string> = {};
  for (const [userId, p] of Object.entries(from)) {
    const have = pins[userId];
    if (!have || (have.key !== p.key && p.accepted > have.accepted)) pins[userId] = p;
    else if (have.key === p.key) {
      const revoked = [...new Set([...(have.revoked ?? []), ...(p.revoked ?? [])])];
      pins[userId] = {
        key: p.key,
        verified: have.verified || p.verified,
        accepted: Math.max(have.accepted, p.accepted),
        ...(revoked.length > 0 ? { revoked } : {}),
      };
    } else if (p.accepted === have.accepted) conflicts[userId] = p.key;
  }
  return { pins, conflicts };
}
