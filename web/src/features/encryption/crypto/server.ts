// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// What the crypto client needs of the server (api/modules/encryption.yaml
// and postMessage), as raw bytes; the worker answers it through the API,
// the tests through a server in memory.

/** The server refused because the state moved on (409): a commit from a
 * past epoch, a message in a past epoch, a group that exists already. */
export class Conflict extends Error {
  constructor(what: string) {
    super(`conflict: ${what}`);
    this.name = 'Conflict';
  }
}

/** The server refused a message because this device's clock is off by
 * more than it allows: the message's id says its time (ADR 0006). */
export class ClockOff extends Error {
  constructor() {
    super('the device clock is off');
    this.name = 'ClockOff';
  }
}

/** The server refused for good (another 4xx): it stored nothing, unlike
 * a 5xx or a lost answer, after which it may have. type is its problem's
 * (docs/reference/problems.md). */
export class Refused extends Error {
  constructor(
    readonly status: number,
    what: string,
    readonly type?: string,
  ) {
    super(`refused (${String(status)}): ${what}`);
    this.name = 'Refused';
  }
}

/** The person's backup keeps as many entries as it may (507). */
export class BackupFull extends Error {
  constructor() {
    super('the key backup is full');
    this.name = 'BackupFull';
  }
}

/** A passkey's wrap of the backup key. */
export interface PasskeyWrap {
  credentialId: Uint8Array;
  wrapped: Uint8Array;
  /** What the person calls it; the server keeps the confirmed one's on a
   * renewal. */
  name?: string;
}

export interface ServerKeys {
  identityKey: Uint8Array;
  recovery: Uint8Array;
  passkeys: PasskeyWrap[];
  /** The backup key's generation; renewing the code makes a new one. */
  generation: number;
}

/** An entry of the backup, encrypted with its generation's backup key. */
export interface ServerEntry {
  generation: number;
  data: Uint8Array;
}

export interface ServerDevice {
  id: string;
  userId: string;
  signatureKey: Uint8Array;
  certificate: Uint8Array;
  inGroup?: boolean;
}

/** A commit members' browsers could not apply, and its poster. */
export interface Skipped {
  epoch: number;
  userId: string;
  deviceId: string;
  at: string;
}

export interface Roster {
  /** Counts the channel's groups; a member's reset starts the next. */
  generation: number;
  /** Who started this generation by a reset, and when. */
  started?: { by: string; at: string };
  epoch: number;
  groupInfo: Uint8Array;
  members: { userId: string; identityKey: Uint8Array | undefined; devices: ServerDevice[] }[];
  strays: string[];
  /** Devices in the group their owner revoked, with the identity key's
   * signature of it, which the client checks. */
  revoked: (ServerDevice & { revocation: Uint8Array })[];
  /** This generation's skipped commits, newest first. */
  skipped: Skipped[];
  /** A commit of this generation that a member reported still stands, so
   * a member may start the channel's next group. */
  reported: boolean;
}

/** A commit as the server lists it, with the GroupInfo its committer
 * posted for the epoch it leads to. */
export interface ServerCommit {
  epoch: number;
  deviceId: string;
  commit: Uint8Array;
  groupInfo: Uint8Array;
}

export interface NewCommit {
  deviceId: string;
  epoch: number;
  commit: Uint8Array;
  groupInfo: Uint8Array;
  welcome?: Uint8Array;
  added: string[];
  removed: string[];
  external: boolean;
}

export interface Server {
  keys(): Promise<ServerKeys | undefined>;
  /** Stores the person's first keys, or with reset replaces theirs, which
   * drops the old backup and devices (Conflict without reset). */
  setUpKeys(k: {
    identityKey: Uint8Array;
    recovery: Uint8Array;
    passkey: PasskeyWrap;
    reset: boolean;
  }): Promise<void>;
  /** Switches to a new backup key of generation, the one after the
   * current, whose entries are stored already (Conflict otherwise). */
  rotate(k: {
    renewal: string;
    generation: number;
    recovery: Uint8Array;
    passkey: PasskeyWrap;
  }): Promise<void>;
  /** Starts renewing the backup key: the renewal and the generation the
   * new key is of; what that generation held is dropped. */
  startRenewal(): Promise<{ renewal: string; generation: number }>;
  addPasskey(p: PasskeyWrap): Promise<void>;
  removePasskey(credentialId: Uint8Array): Promise<void>;
  reportRecovered(method: 'passkey' | 'recoveryCode'): Promise<void>;
  /** Keeps an entry once per dedupe key; Conflict for another generation
   * than the current one, BackupFull when the backup is full. */
  /** An entry; one of the next generation names the renewal that runs. */
  addEntry(e: ServerEntry & { dedupe: Uint8Array; renewal?: string }): Promise<void>;
  /** Entries after the cursor, and the cursor of the next page. */
  entries(cursor?: string): Promise<{ items: ServerEntry[]; next?: string }>;
  /** Deletes the entries of generations before one. */
  pruneEntries(before: number): Promise<void>;
  registerDevice(d: {
    name: string;
    signatureKey: Uint8Array;
    certificate: Uint8Array;
  }): Promise<ServerDevice>;
  /** Revokes a device by the identity key's signature (revocationMessage). */
  removeDevice(deviceId: string, revocation: Uint8Array): Promise<void>;
  /** Keeps KeyPackages, and replaces the last-resort one when given. */
  addKeyPackages(
    deviceId: string,
    packages: Uint8Array[],
    lastResort?: Uint8Array,
  ): Promise<number>;
  /** The group of a channel; undefined before it is made. */
  group(channelId: string): Promise<Roster | undefined>;
  /** Makes the group; Conflict when it exists. */
  createGroup(channelId: string, deviceId: string, groupInfo: Uint8Array): Promise<void>;
  /** The commits from epoch since on: of the current generation, or of
   * the one a reset left while the server keeps it. */
  commits(channelId: string, since: number, generation?: number): Promise<ServerCommit[]>;
  /** The epoch the group moved to; Conflict when it moved on before. */
  postCommit(channelId: string, c: NewCommit): Promise<number>;
  /** Reports the commit made from epoch, which this device could not
   * apply; once enough members report it, the server takes it and every
   * later one out. The group's epoch after: the reported one once skipped.
   * Conflict when no commit was made from it; Refused for one that removes
   * devices, or past the reporter's bound. */
  skipCommit(channelId: string, epoch: number, deviceId: string): Promise<number>;
  /** Starts the channel's next group, whose GroupInfo names it. */
  resetGroup(channelId: string, deviceId: string, groupInfo: Uint8Array): Promise<void>;
  claimKeyPackages(
    channelId: string,
    deviceIds: string[],
  ): Promise<{ deviceId: string; keyPackage: Uint8Array }[]>;
  welcomes(deviceId: string): Promise<{ id: string; channelId: string; welcome: Uint8Array }[]>;
  deleteWelcome(deviceId: string, id: string): Promise<void>;
  /** Posts a sealed message under the id the client chose; Conflict when
   * its epoch is past. Posting the same id again answers the message. */
  postSealed(
    channelId: string,
    m: {
      id: string;
      ciphertext: Uint8Array;
      epoch: number;
      threadRootId?: string;
      attachmentIds?: string[];
      sealedPoll?: SealedPollModes;
      document?: FirstSnapshot;
    },
  ): Promise<{ id: string; ciphertext?: Uint8Array }>;
  /** Casts the caller's ballot on a sealed poll (castSealedBallot);
   * Conflict when its epoch is past, the poll closed, or a ballot is
   * there already and replace is not given or the votes are final. */
  castBallot(
    pollId: string,
    b: { ciphertext: Uint8Array; epoch: number; replace: boolean },
  ): Promise<void>;
  /** The poll key's blind signature of the caller's one token (base64);
   * the same request gets the same one again. Conflict when the epoch is
   * past, the poll closed, or the caller asked for another before. */
  issueBallotToken(pollId: string, r: BallotTokenRequest & { deviceId: string }): Promise<string>;
  /** Puts an anonymous ballot in the box, in a request that carries no
   * session. Conflict when the poll closed or a later revision is there. */
  castAnonymousBallot(pollId: string, ballot: AnonymousBallot): Promise<void>;
  /** A closed anonymous poll's box; none where too few voted. */
  anonymousBallots(pollId: string): Promise<{ items: AnonymousBallot[]; tooFew: boolean }>;
  /** Who asked for a token of a closed anonymous poll, and how many more
   * requests went with their account. */
  ballotTokens(
    pollId: string,
  ): Promise<{ items: (BallotTokenRequest & { userId: string })[]; erased: number }>;
}

/** A member's request for the token of an anonymous poll, signed by their
 * device; bytes in base64, as in the signed text. */
export interface BallotTokenRequest {
  generation: number;
  epoch: number;
  /** The poll's as the device opened it (groups/pollKeys.ts). */
  digest: string;
  blinded: string;
  signature: string;
}

/** An anonymous ballot as the server keeps it; bytes in base64, as in the
 * signed text. */
export interface AnonymousBallot {
  key: string;
  randomizer: string;
  token: string;
  revision: number;
  nonce: string;
  ciphertext: string;
  signature: string;
}

/** A document a message brings along: its first snapshot, sealed in the
 * message's epoch, which the server stores together with it. */
export interface FirstSnapshot {
  documentId: string;
  ref: string;
  schema: number;
  snapshot: string;
}

/** What the server reads of a sealed poll: its modes and when it closes
 * (NewSealedPoll); the question and options are in the ciphertext. */
export interface SealedPollModes {
  votes: 'changeable' | 'final';
  closesAt?: string;
  /** With the poll's signing key and, as it is posted, its digest; the
   * ballots are open without. */
  ballot?: 'anonymous';
  keyId?: string;
  digest?: string;
}
