// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The crypto client's server on the API (api/modules/encryption.yaml and
// postMessage): bytes go as base64, 409 is a Conflict, other problems throw
// as the app's ProblemError.
import { everyPage, timedClient } from '../../api/client';
import { Unreachable, fail, serversProblem } from '../../api/problem';
import { accountSignal } from '../identity';
import {
  BackupFull,
  ClockOff,
  Conflict,
  type FirstSnapshot,
  Refused,
  type Server,
  fromBase64 as un,
  toBase64 as b64,
} from './crypto';

/** How long one request of the crypto engine may take. The engine runs
 * one operation at a time for all of a person's tabs, so a request that
 * hangs would hold up every one; it fails instead and frees the queue. */
export const engineRequestTimeout = { ms: 30_000 };

const api = timedClient(engineRequestTimeout, accountSignal);

/** For an anonymous ballot alone: the request carries no session, comes
 * from no page and is kept in no cache. It does not end with the session,
 * which would tie the two together. */
const nobodysApi = timedClient(engineRequestTimeout, () => new AbortController().signal);
const nobodys = { credentials: 'omit', referrerPolicy: 'no-referrer', cache: 'no-store' } as const;

type Answer<T> = { data?: T; error?: { status: number; title: string }; response: Response };

/** The answer's data; 409 as a Conflict, 507 as BackupFull, another 4xx
 * as Refused (the server stored nothing), the rest as the app's problem.
 * The engine acts on the first three for good, so they come from the
 * server's own problem alone; a failure of something in between may pass
 * (Unreachable). */
function ok<T>(a: Answer<T>): T {
  const { status } = a.response;
  if (a.error || !a.response.ok) {
    const error = serversProblem(a.error, a.response);
    if (!error) throw new Unreachable(new Error(`no problem of the server's: ${String(status)}`));
    if (status === 409) throw new Conflict(error.title);
    if (status === 507) throw new BackupFull();
    if (status >= 400 && status < 500 && status !== 401)
      throw new Refused(status, error.title, error.type);
    fail(error, a.response);
  }
  return a.data as T;
}

/** The device's clock is more than 5 minutes off the server's. */
function clockOff(response: Response): boolean {
  const date = Date.parse(response.headers.get('Date') ?? '');
  return !Number.isNaN(date) && Math.abs(Date.now() - date) > 5 * 60_000;
}

/** The most ballots or requests one page lists (the API's). */
const listed = 200;

const message = (messageId: string) => ({ params: { path: { messageId } } });
const device = (deviceId: string) => ({ params: { path: { deviceId } } });
const wrap = (p: { credentialId: Uint8Array; wrapped: Uint8Array; name?: string }) => ({
  credentialId: b64(p.credentialId),
  wrapped: b64(p.wrapped),
  ...(p.name ? { name: p.name } : {}),
});
/** A passkey's credential id as its path names it: base64url, no padding. */
const urlId = (id: Uint8Array) =>
  b64(id).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
const unDevice = (d: {
  id: string;
  userId: string;
  signatureKey: string;
  certificate: string;
  inGroup?: boolean;
}) => ({
  id: d.id,
  userId: d.userId,
  signatureKey: un(d.signatureKey),
  certificate: un(d.certificate),
  inGroup: d.inGroup === true,
});
const channel = (channelId: string) => ({ path: { channelId } });

/** Posts a message with the document it brings along: the server stores
 * both or neither. */
async function postDocument(
  channelId: string,
  m: { id: string; ciphertext: Uint8Array; epoch: number },
  first: FirstSnapshot,
) {
  const answer = await api.POST('/channels/{channelId}/sealed-documents', {
    params: channel(channelId),
    body: { messageId: m.id, ciphertext: b64(m.ciphertext), epoch: m.epoch, ...first },
  });
  refuseClock(answer);
  return { id: ok(answer).messageId };
}

/** The message's id carries this device's time, which the server takes
 * within 5 minutes of its own: a refusal then is the clock's. */
function refuseClock(answer: Answer<unknown>) {
  const { error, response } = answer;
  if (response.status === 400 && serversProblem(error, response) && clockOff(response))
    throw new ClockOff();
}

export const apiServer: Server = {
  async keys() {
    const k = ok(await api.GET('/encryption/keys')).keys;
    return (
      k && {
        identityKey: un(k.identityKey),
        recovery: un(k.recovery),
        generation: k.generation,
        passkeys: k.passkeys.map((p) => ({
          credentialId: un(p.credentialId),
          wrapped: un(p.wrapped),
          ...(p.name ? { name: p.name } : {}),
        })),
      }
    );
  },
  async setUpKeys(k) {
    ok(
      await api.PUT('/encryption/keys', {
        body: {
          identityKey: b64(k.identityKey),
          recovery: b64(k.recovery),
          passkey: wrap(k.passkey),
          reset: k.reset,
        },
      }),
    );
  },
  async rotate(k) {
    ok(
      await api.PUT('/encryption/keys/recovery', {
        body: {
          renewal: k.renewal,
          generation: k.generation,
          recovery: b64(k.recovery),
          passkey: wrap(k.passkey),
        },
      }),
    );
  },
  async startRenewal() {
    return ok(await api.POST('/encryption/keys/renewal', {}));
  },
  async addPasskey(p) {
    ok(await api.POST('/encryption/keys/passkeys', { body: wrap(p) }));
  },
  async removePasskey(credentialId) {
    ok(
      await api.DELETE('/encryption/keys/passkeys/{credentialId}', {
        params: { path: { credentialId: urlId(credentialId) } },
      }),
    );
  },
  async reportRecovered(method) {
    ok(await api.POST('/encryption/keys/recovered', { body: { method } }));
  },
  async addEntry(e) {
    ok(
      await api.POST('/encryption/backup/entries', {
        body: {
          data: b64(e.data),
          dedupe: b64(e.dedupe),
          generation: e.generation,
          ...(e.renewal ? { renewal: e.renewal } : {}),
        },
      }),
    );
  },
  async pruneEntries(before) {
    ok(await api.DELETE('/encryption/backup/entries', { params: { query: { before } } }));
  },
  async entries(cursor) {
    const page = ok(
      await api.GET('/encryption/backup/entries', {
        params: { query: { limit: 100, ...(cursor ? { cursor } : {}) } },
      }),
    );
    return {
      items: page.items.map((e) => ({ generation: e.generation, data: un(e.data) })),
      ...(page.nextCursor ? { next: page.nextCursor } : {}),
    };
  },
  async registerDevice(d) {
    const r = ok(
      await api.POST('/encryption/devices', {
        body: { name: d.name, signatureKey: b64(d.signatureKey), certificate: b64(d.certificate) },
      }),
    );
    return unDevice(r);
  },
  async removeDevice(deviceId, revocation) {
    ok(
      await api.PUT('/encryption/devices/{deviceId}/revocation', {
        ...device(deviceId),
        body: { revocation: b64(revocation) },
      }),
    );
  },
  async addKeyPackages(deviceId, packages, lastResort) {
    const r = ok(
      await api.POST('/encryption/devices/{deviceId}/key-packages', {
        ...device(deviceId),
        body: {
          keyPackages: packages.map(b64),
          ...(lastResort ? { lastResort: b64(lastResort) } : {}),
        },
      }),
    );
    return r.count;
  },
  async group(channelId) {
    const g = ok(
      await api.GET('/encryption/channels/{channelId}/group', { params: channel(channelId) }),
    ).group;
    return (
      g && {
        generation: g.generation,
        ...(g.startedBy && g.startedAt ? { started: { by: g.startedBy, at: g.startedAt } } : {}),
        skipped: g.skipped.map((k) => ({
          epoch: k.epoch,
          userId: k.userId,
          deviceId: k.deviceId,
          at: k.createdAt,
        })),
        reported: g.reported,
        epoch: g.epoch,
        groupInfo: un(g.groupInfo),
        strays: g.strays,
        revoked: g.revoked.flatMap((d) =>
          d.revocation ? [{ ...unDevice(d), revocation: un(d.revocation) }] : [],
        ),
        members: g.members.map((m) => ({
          userId: m.userId,
          identityKey: m.identityKey === undefined ? undefined : un(m.identityKey),
          devices: m.devices.map(unDevice),
        })),
      }
    );
  },
  async createGroup(channelId, deviceId, groupInfo) {
    ok(
      await api.PUT('/encryption/channels/{channelId}/group', {
        params: channel(channelId),
        body: { deviceId, groupInfo: b64(groupInfo) },
      }),
    );
  },
  async commits(channelId, since, generation) {
    const r = ok(
      await api.GET('/encryption/channels/{channelId}/commits', {
        params: {
          ...channel(channelId),
          query: { since, ...(generation === undefined ? {} : { generation }) },
        },
      }),
    );
    return r.items.map((c) => ({
      epoch: c.epoch,
      deviceId: c.deviceId,
      commit: un(c.commit),
      groupInfo: un(c.groupInfo),
    }));
  },
  async skipCommit(channelId, epoch, deviceId) {
    const r = ok(
      await api.POST('/encryption/channels/{channelId}/commits/{epoch}/skip', {
        params: { path: { channelId, epoch } },
        body: { deviceId },
      }),
    );
    return r.epoch;
  },
  async resetGroup(channelId, deviceId, groupInfo) {
    ok(
      await api.POST('/encryption/channels/{channelId}/group/reset', {
        params: channel(channelId),
        body: { deviceId, groupInfo: b64(groupInfo) },
      }),
    );
  },
  async postCommit(channelId, c) {
    const r = ok(
      await api.POST('/encryption/channels/{channelId}/commits', {
        params: channel(channelId),
        body: {
          deviceId: c.deviceId,
          epoch: c.epoch,
          commit: b64(c.commit),
          groupInfo: b64(c.groupInfo),
          ...(c.welcome ? { welcome: b64(c.welcome) } : {}),
          added: c.added,
          removed: c.removed,
          external: c.external,
        },
      }),
    );
    return r.epoch;
  },
  async claimKeyPackages(channelId, deviceIds) {
    const r = ok(
      await api.POST('/encryption/channels/{channelId}/key-packages', {
        params: channel(channelId),
        body: { deviceIds },
      }),
    );
    return r.items.map((k) => ({ deviceId: k.deviceId, keyPackage: un(k.keyPackage) }));
  },
  async welcomes(deviceId) {
    const r = ok(await api.GET('/encryption/devices/{deviceId}/welcomes', device(deviceId)));
    return r.items.map((w) => ({ id: w.id, channelId: w.channelId, welcome: un(w.welcome) }));
  },
  async deleteWelcome(deviceId, welcomeId) {
    ok(
      await api.DELETE('/encryption/devices/{deviceId}/welcomes/{welcomeId}', {
        params: { path: { deviceId, welcomeId } },
      }),
    );
  },
  async postSealed(channelId, m) {
    if (m.document) return postDocument(channelId, m, m.document);
    const answer = await api.POST('/channels/{channelId}/messages', {
      params: channel(channelId),
      body: {
        markdown: '',
        id: m.id,
        ciphertext: b64(m.ciphertext),
        epoch: m.epoch,
        ...(m.threadRootId ? { threadRootId: m.threadRootId } : {}),
        ...(m.attachmentIds ? { attachmentIds: m.attachmentIds } : {}),
        ...(m.sealedPoll ? { sealedPoll: m.sealedPoll } : {}),
      },
    });
    refuseClock(answer);
    const { id, ciphertext } = ok(answer);
    return { id, ...(ciphertext ? { ciphertext: un(ciphertext) } : {}) };
  },

  async castBallot(pollId, b) {
    ok(
      await api.POST('/messages/{messageId}/ballots', {
        params: { path: { messageId: pollId } },
        body: { ciphertext: b64(b.ciphertext), epoch: b.epoch, replace: b.replace },
      }),
    );
  },

  async issueBallotToken(pollId, body) {
    const answer = await api.POST('/messages/{messageId}/ballot-tokens', {
      ...message(pollId),
      body,
    });
    return ok(answer).blindSignature;
  },
  async castAnonymousBallot(pollId, ballot) {
    ok(await nobodysApi.POST('/anonymous-ballots', { ...nobodys, body: { pollId, ballot } }));
  },
  async anonymousBallots(pollId) {
    let tooFew = false;
    const items = await everyPage(async (at) => {
      const page = ok(
        await api.GET('/messages/{messageId}/anonymous-ballots', {
          params: { path: { messageId: pollId }, query: { limit: listed, ...at } },
        }),
      );
      tooFew ||= page.tooFew;
      return page;
    });
    return { items, tooFew };
  },
  async ballotTokens(pollId) {
    let erased = 0;
    const items = await everyPage(async (at) => {
      const page = ok(
        await api.GET('/messages/{messageId}/ballot-tokens', {
          params: { path: { messageId: pollId }, query: { limit: listed, ...at } },
        }),
      );
      erased = page.erased;
      return page;
    });
    return { items, erased };
  },
};
