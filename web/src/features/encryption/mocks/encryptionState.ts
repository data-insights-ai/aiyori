// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { mockRealtime } from '../../../mocks/realtime';
import { id, me, state as chat } from '../../chat/mocks/chatState';

type Keys = components['schemas']['EncryptionKeys'];
type Device = components['schemas']['EncryptionDevice'];
type Commit = components['schemas']['Commit'];
type Welcome = components['schemas']['Welcome'];
type Entry = components['schemas']['BackupEntry'];

// The delivery and authentication service of the mock server: keys,
// devices, KeyPackages, each encrypted channel's group with its commits,
// and the welcomes, all opaque base64 as on the server. It checks what the
// server checks of names (members, devices, epochs), not certificates.

export interface Group {
  generation: number;
  startedBy?: string;
  startedAt: string;
  epoch: number;
  groupInfo: string;
  /** The GroupInfo the generation started with. */
  initial: string;
  seats: Set<string>;
  skipped: components['schemas']['SkippedCommit'][];
}

/** A commit as the mock keeps it: with its poster and what it changed. */
export type KeptCommit = Commit & {
  channelId: string;
  userId: string;
  added: string[];
  removed: string[];
};

export const state = {
  keys: new Map<string, Keys>(),
  devices: new Map<string, Device & { revoked?: boolean }>(),
  packages: new Map<string, string[]>(),
  lastResort: new Map<string, string>(),
  groups: new Map<string, Group>(),
  commits: [] as KeptCommit[],
  welcomes: [] as (Welcome & { deviceId: string })[],
  entries: [] as (Entry & { userId: string; dedupe: string })[],
  /** The commits of the generation a reset left, by channel, kept for
   * the browsers that were behind. */
  left: new Map<string, KeptCommit[]>(),
  /** Members' reports of commits their browsers could not apply. */
  reports: [] as { commit: KeptCommit; reporter: string }[],
  /** The renewal of the backup key each person's browser started. */
  renewals: new Map<string, string>(),
};

/** Empties the mock; tests call it. */
export function resetEncryptionMock() {
  state.keys.clear();
  state.devices.clear();
  state.packages.clear();
  state.lastResort.clear();
  state.groups.clear();
  state.commits = [];
  state.left.clear();
  state.reports = [];
  state.welcomes = [];
  state.entries = [];
  state.renewals.clear();
}

export { id, me };

export const now = () => new Date().toISOString();

/** Whether the signed-in person is a member of an encrypted channel. */
export const memberOf = (channelId: string) =>
  chat.channels.find((c) => c.id === channelId)?.encrypted === true &&
  chat.members.get(channelId)?.has(me()) === true;

export const membersOf = (channelId: string) => [...(chat.members.get(channelId) ?? [])];

/** The signed-in person's device that is not revoked. */
export const ownDevice = (deviceId: string) => {
  const d = state.devices.get(deviceId);
  return d && !d.revoked && d.userId === me() ? d : undefined;
};

/** Devices in the group whose owner left or that were revoked. */
export const strays = (channelId: string) => {
  const g = state.groups.get(channelId);
  const members = membersOf(channelId);
  return [...(g?.seats ?? [])].filter((id) => {
    const d = state.devices.get(id);
    return !d || d.revoked === true || !members.includes(d.userId);
  });
};

export const emitTo = (topic: string, type: string, ids: Record<string, string>) => {
  mockRealtime.emit(topic, { type, ...ids });
};

/** A device as anyone sees it: without its name. */
export const shown = (d: Device) => ({
  id: d.id,
  userId: d.userId,
  signatureKey: d.signatureKey,
  certificate: d.certificate,
  createdAt: d.createdAt,
});
