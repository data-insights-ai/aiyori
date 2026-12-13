// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The test server's groups (index.ts), with the rules of the encryption
// module (internal/modules/encryption/internal/mlsgroups): commits ordered by
// epoch; adds only of members' devices not in the group; a device joining
// by itself only when its owner sits in it; removes only of strays and own
// devices; a commit skipped once members report it (at least 2 and more
// than half of the others in the group; never one that removes devices),
// taken out with every later one, the seats and welcomes they made with
// them; a member whose commits were skipped 5 times refused, and a reporter
// bound to 5 reports of one poster; and a member's reset, from a device in
// the group, starting the next generation.
import { groupInfoGroup } from '../mls/mls';
import { Conflict, type NewCommit, Refused, type Skipped } from '../server';

/** A commit as the server keeps it, with what it changed. */
export interface Kept {
  epoch: number;
  deviceId: string;
  userId: string;
  commit: Uint8Array;
  groupInfo: Uint8Array;
  added: string[];
  removed: string[];
  welcomes: string[];
}

export interface Group {
  generation: number;
  started?: { by: string; at: string };
  epoch: number;
  groupInfo: Uint8Array;
  /** The GroupInfo the generation started with. */
  initial: Uint8Array;
  seats: Set<string>;
  commits: Kept[];
  skipped: Skipped[];
  /** Members' reports of commits they could not apply. */
  reports: { commit: Kept; reporter: string }[];
  /** The commits of the generation a reset left, kept for the browsers
   * that were behind. */
  left?: Kept[];
}

/** Skipped commits after which a member may not commit. */
export const maxSkipped = 5;

/** What the group rules need of the server's state. */
export interface Held {
  groups: Map<string, Group>;
  members: Map<string, Set<string>>;
  devices: Map<string, { userId: string; revoked?: boolean }>;
  welcomes: { id: string; deviceId: string; channelId: string; welcome: Uint8Array }[];
  strays(channelId: string): string[];
}

/** The channel's group, when the device sits in it. */
function seated(w: Held, channelId: string, deviceId: string) {
  const g = w.groups.get(channelId);
  if (!g) throw new Refused(404, 'group');
  if (!g.seats.has(deviceId)) throw new Refused(403, 'seat');
  return g;
}

/** A new group's GroupInfo must name the channel's generation at epoch 0. */
function startsAt(groupInfo: Uint8Array, channelId: string, generation: number) {
  const g = groupInfoGroup(groupInfo);
  if (g?.channelId !== channelId || g.generation !== generation)
    throw new Refused(422, 'groupInfo: the group of this generation');
}

export function create(w: Held, channelId: string, deviceId: string, groupInfo: Uint8Array) {
  if (w.groups.has(channelId)) throw new Conflict('group');
  startsAt(groupInfo, channelId, 0);
  w.groups.set(channelId, {
    generation: 0,
    epoch: 0,
    groupInfo,
    initial: groupInfo,
    seats: new Set([deviceId]),
    commits: [],
    skipped: [],
    reports: [],
  });
}

export function reset(
  w: Held,
  channelId: string,
  by: { userId: string; deviceId: string },
  groupInfo: Uint8Array,
) {
  const g = seated(w, channelId, by.deviceId);
  if (g.reports.length === 0) throw new Conflict('no reported commit stands in the group');
  if (g.skipped.filter((s) => s.userId === by.userId).length >= maxSkipped)
    throw new Refused(429, 'too many skipped commits');
  startsAt(groupInfo, channelId, g.generation + 1);
  w.welcomes.splice(0, w.welcomes.length, ...w.welcomes.filter((x) => x.channelId !== channelId));
  w.groups.set(channelId, {
    generation: g.generation + 1,
    started: { by: by.userId, at: new Date().toISOString() },
    epoch: 0,
    groupInfo,
    initial: groupInfo,
    seats: new Set([by.deviceId]),
    commits: [],
    skipped: [],
    reports: [],
    left: g.commits,
  });
}

/** The commits of the current generation, or of the one a reset left. */
export function commitsOf(g: Group | undefined, generation = g?.generation) {
  if (!g || generation === g.generation) return g?.commits ?? [];
  if (generation === g.generation - 1 && g.left) return g.left;
  throw new Refused(404, 'generation');
}

/** Orders a commit: only one made from the current epoch wins. */
export function commit(w: Held, channelId: string, me: string, c: NewCommit) {
  const g = w.groups.get(channelId);
  if (!g) throw new Refused(404, 'group');
  if (g.skipped.filter((s) => s.userId === me).length >= maxSkipped)
    throw new Refused(429, 'too many skipped commits');
  if (g.epoch !== c.epoch) throw new Conflict('epoch');
  fits(w, channelId, me, c);
  const welcomes = (c.welcome && !c.external ? c.added : []).map((deviceId) => {
    const id = crypto.randomUUID();
    w.welcomes.push({ id, deviceId, channelId, welcome: c.welcome ?? new Uint8Array() });
    return id;
  });
  // A device that sits in the group already and rejoins keeps its seat.
  const added = c.external && g.seats.has(c.deviceId) ? [] : c.added;
  g.commits.push({ ...c, userId: me, added, welcomes });
  g.epoch += 1;
  g.groupInfo = c.groupInfo;
  for (const id of c.removed) g.seats.delete(id);
  for (const id of added) g.seats.add(id);
  return g.epoch;
}

function fits(w: Held, channelId: string, me: string, c: NewCommit) {
  const g = w.groups.get(channelId);
  if (!g) throw new Refused(404, 'group');
  const sits = g.seats.has(c.deviceId);
  if (!sits && !c.external) throw new Refused(403, 'seat');
  const mine = [...g.seats].some((id) => {
    const d = w.devices.get(id);
    return d?.userId === me && !d.revoked;
  });
  if (!sits && !mine) throw new Refused(403, 'a new person comes in by an add');
  const members = w.members.get(channelId) ?? new Set();
  const strays = w.strays(channelId);
  const addable = (id: string) => {
    const d = w.devices.get(id);
    return d !== undefined && d.revoked !== true && members.has(d.userId) && !g.seats.has(id);
  };
  if (!c.external && !c.added.every(addable)) throw new Refused(422, 'added');
  const removable = (id: string) => strays.includes(id) || w.devices.get(id)?.userId === me;
  if (!c.removed.every(removable)) throw new Refused(403, 'removed');
}

/** A member's report of the commit made from epoch; once enough members
 * report it, it and every later one go. The group's epoch after. */
export function skip(
  w: Held,
  channelId: string,
  epoch: number,
  by: { userId: string; deviceId: string },
) {
  const g = seated(w, channelId, by.deviceId);
  const at = g.commits.findIndex((c) => c.epoch === epoch);
  const first = g.commits[at];
  if (!first) throw new Conflict('no commit from that epoch');
  if (g.commits.slice(at).some((c) => c.removed.length > 0))
    throw new Refused(403, 'a commit that removes devices is not skipped');
  const mine = g.reports.filter((x) => x.reporter === by.userId);
  if (mine.filter((x) => x.commit.userId === first.userId).length >= maxSkipped)
    throw new Refused(429, 'too many reports of one poster');
  if (!mine.some((x) => x.commit === first)) g.reports.push({ commit: first, reporter: by.userId });
  const reporters = new Set(
    g.reports
      .filter((x) => x.commit === first && x.reporter !== first.userId)
      .map((x) => x.reporter),
  );
  const others = new Set(
    [...g.seats].flatMap((id) => {
      const d = w.devices.get(id);
      return d && !d.revoked && d.userId !== first.userId ? [d.userId] : [];
    }),
  );
  if (reporters.size < 2 || reporters.size * 2 <= others.size) return g.epoch;
  return rollBack(w, g, at);
}

/** Takes the commit at index at and every later one out; its epoch. */
function rollBack(w: Held, g: Group, at: number) {
  const first = g.commits[at];
  if (!first) throw new Conflict('no commit');
  const epoch = first.epoch;
  for (const c of g.commits.splice(at).reverse()) {
    for (const id of c.added) g.seats.delete(id);
    for (const id of c.removed) g.seats.add(id);
    const gone = new Set(c.welcomes);
    w.welcomes.splice(0, w.welcomes.length, ...w.welcomes.filter((x) => !gone.has(x.id)));
  }
  g.epoch = epoch;
  g.groupInfo = g.commits.at(-1)?.groupInfo ?? g.initial;
  g.skipped.unshift({
    epoch,
    userId: first.userId,
    deviceId: first.deviceId,
    at: new Date().toISOString(),
  });
  return epoch;
}
