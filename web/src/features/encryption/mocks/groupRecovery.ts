// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The mock server's recovery of a group that cannot go on, as the
// encryption module has it: members' browsers report a commit none can
// apply, and once at least 2 and more than half of the others in the group
// did, it and every later commit go, with their seats and welcomes (never
// one that removes devices); its poster is listed and, after maxSkips, may
// not commit; a reporter reports one poster at most maxSkips times; and,
// while a reported commit stands, a member resets the channel's group to
// its next generation, the left one's commits kept.
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import {
  type Group,
  type KeptCommit,
  emitTo,
  me,
  memberOf,
  now,
  ownDevice,
  state,
} from './encryptionState';

/** Skipped commits after which a member may not commit. */
const maxSkips = 5;

const refuse = (status: 403 | 404 | 409 | 429) => ({ body: problem(status), init: { status } });

/** Starts a generation of the channel's group with the caller's device;
 * one after the first names the caller as who started it. */
export function start(
  channelId: string,
  body: { deviceId: string; groupInfo: string },
  generation: number,
) {
  state.groups.set(channelId, {
    generation,
    ...(generation > 0 ? { startedBy: me() } : {}),
    startedAt: now(),
    epoch: 0,
    groupInfo: body.groupInfo,
    initial: body.groupInfo,
    seats: new Set([body.deviceId]),
    skipped: [],
  });
}

/** Whether the caller's commits were skipped too often to commit. */
export const throttled = (channelId: string) =>
  (state.groups.get(channelId)?.skipped.filter((s) => s.userId === me()).length ?? 0) >= maxSkips;

/** Keeps a commit the server took, with what it changed, for a skip to
 * undo; the epoch it leads to. */
/** The commits of a channel's current generation, or of the one a reset
 * left when generation names it; undefined for any other. */
export function keptOf(channelId: string, generation: string | null) {
  const g = state.groups.get(channelId);
  if (generation === null || Number(generation) === g?.generation) return state.commits;
  if (g && Number(generation) === g.generation - 1) return state.left.get(channelId) ?? [];
  return undefined;
}

export function keep(channelId: string, body: components['schemas']['NewCommit']) {
  const g = state.groups.get(channelId);
  if (!g) throw new Error('no group');
  // A device that sits in the group already and rejoins keeps its seat.
  const added = body.external && g.seats.has(body.deviceId) ? [] : (body.added ?? []);
  state.commits.push({
    channelId,
    epoch: g.epoch,
    deviceId: body.deviceId,
    userId: me(),
    commit: body.commit,
    groupInfo: body.groupInfo,
    added,
    removed: body.removed ?? [],
    createdAt: now(),
  });
  g.epoch += 1;
  g.groupInfo = body.groupInfo;
  for (const d of body.removed ?? []) g.seats.delete(d);
  for (const d of added) g.seats.add(d);
  return g.epoch;
}

/** Whether the commit's reporters are at least 2 and more than half of
 * the others in the group, its poster aside. */
function quorum(g: Group, first: KeptCommit) {
  // Who reported it, and who else sits in the group, the poster aside.
  const reporters = new Set<string>();
  for (const x of state.reports)
    if (x.commit === first && x.reporter !== first.userId) reporters.add(x.reporter);
  const others = new Set<string>();
  for (const id of g.seats) {
    const owner = state.devices.get(id);
    if (owner?.revoked !== true && owner?.userId !== undefined && owner.userId !== first.userId)
      others.add(owner.userId);
  }
  return reporters.size >= 2 && reporters.size * 2 > others.size;
}

/** The caller's report of the commit made from epoch: whether it is
 * skipped now, or the status it is refused with. */
function report(channelId: string, epoch: number): boolean | 403 | 409 | 429 {
  const g = state.groups.get(channelId);
  const kept = state.commits.filter((c) => c.channelId === channelId);
  const first = kept.find((c) => c.epoch === epoch);
  if (!g || !first) return 409;
  if (kept.some((c) => c.epoch >= epoch && c.removed.length > 0)) return 403;
  const mine = state.reports.filter((x) => x.reporter === me());
  const ofPoster = mine.filter(
    (x) => x.commit.userId === first.userId && x.commit.channelId === channelId,
  );
  if (ofPoster.length >= maxSkips) return 429;
  if (!mine.some((x) => x.commit === first)) state.reports.push({ commit: first, reporter: me() });
  if (!quorum(g, first)) return false;
  skip(channelId, epoch);
  return true;
}

/** Takes the commit made from epoch and every later one out. */
function skip(channelId: string, epoch: number) {
  const g = state.groups.get(channelId);
  const kept = state.commits.filter((c) => c.channelId === channelId);
  const first = kept.find((c) => c.epoch === epoch);
  if (!g || !first) return;
  for (const c of kept.filter((x) => x.epoch >= epoch).reverse()) {
    for (const d of c.added) g.seats.delete(d);
    for (const d of c.removed) g.seats.add(d);
  }
  state.commits = state.commits.filter((c) => c.channelId !== channelId || c.epoch < epoch);
  state.welcomes = state.welcomes.filter((w) => w.channelId !== channelId || w.epoch <= epoch);
  g.epoch = epoch;
  g.groupInfo = kept.find((c) => c.epoch === epoch - 1)?.groupInfo ?? g.initial;
  g.skipped.unshift({
    epoch,
    userId: first.userId,
    deviceId: first.deviceId,
    createdAt: now(),
  });
}

export const recoveryHandlers = [
  http.post(
    '/encryption/channels/{channelId}/commits/{epoch}/skip',
    async ({ params, request, response }) => {
      const { deviceId } = await request.json();
      const g = state.groups.get(params.channelId);
      if (!memberOf(params.channelId) || !ownDevice(deviceId) || !g)
        return response('default').json(refuse(404).body, refuse(404).init);
      if (!g.seats.has(deviceId))
        return response('default').json(refuse(403).body, refuse(403).init);
      const done = report(params.channelId, Number(params.epoch));
      if (typeof done === 'number')
        return response('default').json(refuse(done).body, refuse(done).init);
      if (done)
        emitTo(`channel:${params.channelId}`, 'encryption.committed', {
          channelId: params.channelId,
        });
      return response(200).json({ epoch: g.epoch });
    },
  ),
  http.post(
    '/encryption/channels/{channelId}/group/reset',
    async ({ params, request, response }) => {
      const body = await request.json();
      const g = state.groups.get(params.channelId);
      if (!memberOf(params.channelId) || !ownDevice(body.deviceId) || !g)
        return response('default').json(refuse(404).body, refuse(404).init);
      if (!g.seats.has(body.deviceId))
        return response('default').json(refuse(403).body, refuse(403).init);
      if (throttled(params.channelId))
        return response('default').json(refuse(429).body, refuse(429).init);
      // Only while a commit a member reported stands.
      if (!state.reports.some((x) => x.commit.channelId === params.channelId))
        return response('default').json(refuse(409).body, refuse(409).init);
      const ofChannel = (c: KeptCommit) => c.channelId === params.channelId;
      state.left.set(params.channelId, state.commits.filter(ofChannel));
      state.commits = state.commits.filter((c) => !ofChannel(c));
      state.reports = state.reports.filter((x) => !ofChannel(x.commit));
      state.welcomes = state.welcomes.filter((w) => w.channelId !== params.channelId);
      start(params.channelId, body, g.generation + 1);
      emitTo(`channel:${params.channelId}`, 'encryption.committed', {
        channelId: params.channelId,
      });
      return response(201).json({ epoch: 0 });
    },
  ),
];
