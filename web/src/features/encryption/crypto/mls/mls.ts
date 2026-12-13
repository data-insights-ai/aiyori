// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The MLS operations of one device on ts-mls (docs/adr/0006, "Library"):
// ciphersuite 0x0001, a basic credential `<userId>:<deviceId>`, groups
// whose commits carry the ratchet tree, and GroupInfo with the external
// public key so a device of a member can join by itself.
import {
  type AuthenticationService,
  type CiphersuiteImpl,
  type ClientState,
  type KeyPackage,
  type MlsContext,
  type PrivateKeyPackage,
  type Proposal,
  clientStateDecoder,
  clientStateEncoder,
  createApplicationMessage,
  createCommit,
  createGroup,
  createGroupInfoWithExternalPubAndRatchetTree,
  decode,
  defaultKeyRetentionConfig,
  defaultLifetimeConfig,
  defaultKeyPackageEqualityConfig,
  defaultPaddingConfig,
  defaultProposalTypes,
  encode,
  generateKeyPackageWithKey,
  getCiphersuiteImpl,
  joinGroup,
  joinGroupExternal,
  makeCustomExtension,
  makeKeyPackageRef,
  privateKeyPackageDecoder,
  privateKeyPackageEncoder,
  processMessage,
  protocolVersions,
  wireformats,
  zeroOutUint8Array,
} from 'ts-mls';

import {
  commitEpoch,
  credentialOf,
  credentialOwner,
  groupIdOf,
  groupInfoContext,
  groupOfId,
  hex,
  unwrap,
  wrap,
} from './wire';

export {
  commitEpoch,
  credentialOf,
  credentialOwner,
  epochOf,
  groupIdOf,
  groupInfoChannel,
  groupInfoGroup,
  keyPackageOwner,
  messageGroup,
  welcomeRefs,
} from './wire';

const encoder = new TextEncoder();

const suite = 'MLS_128_DHKEMX25519_AES128GCM_SHA256_Ed25519';

let impl: Promise<CiphersuiteImpl> | undefined;

/** The ciphersuite's implementation, made once. */
export const ciphersuite = () => (impl ??= getCiphersuiteImpl(suite));

/** A device's signing keys and who it is. */
export interface DeviceKeys {
  userId: string;
  deviceId: string;
  signKey: Uint8Array;
  publicKey: Uint8Array;
}

/** The context of one operation, with the authentication service that
 * checks every credential the group meets. Old epochs' keys are kept a
 * while so a message that crossed a commit still opens. */
export async function contextOf(authService: AuthenticationService): Promise<MlsContext> {
  return {
    cipherSuite: await ciphersuite(),
    authService,
    clientConfig: {
      keyRetentionConfig: { ...defaultKeyRetentionConfig, retainKeysForEpochs: 8 },
      lifetimeConfig: defaultLifetimeConfig,
      keyPackageEqualityConfig: defaultKeyPackageEqualityConfig,
      paddingConfig: defaultPaddingConfig,
    },
  };
}

/** A KeyPackage: its public MLSMessage for the server and its private
 * part, which stays on the device until a welcome uses it. */
export interface NewKeyPackage {
  ref: string;
  public: Uint8Array;
  private: Uint8Array;
}

/** The last_resort KeyPackage extension (RFC 9420, section 17.3): the
 * server hands such a KeyPackage out when no other is left, more than
 * once, and the device keeps its private part. */
const lastResortExtension = 0x000a;

/** New KeyPackages of the device; lastResort makes them last-resort ones. */
export async function keyPackages(
  device: DeviceKeys,
  n: number,
  lastResort = false,
): Promise<NewKeyPackage[]> {
  const cs = await ciphersuite();
  const out: NewKeyPackage[] = [];
  for (let i = 0; i < n; i++) {
    const kp = await generateKeyPackageWithKey({
      credential: credentialOf(device.userId, device.deviceId),
      signatureKeyPair: { signKey: device.signKey, publicKey: device.publicKey },
      cipherSuite: cs,
      ...(lastResort
        ? {
            extensions: [
              makeCustomExtension({
                extensionType: lastResortExtension,
                extensionData: new Uint8Array(),
              }),
            ],
          }
        : {}),
    });
    out.push({
      ref: hex(await makeKeyPackageRef(kp.publicPackage, cs.hash)),
      public: wrap({
        wireformat: wireformats.mls_key_package,
        version: protocolVersions.mls10,
        keyPackage: kp.publicPackage,
      }),
      private: encode(privateKeyPackageEncoder, kp.privatePackage),
    });
  }
  return out;
}

const keyPackageOf = (bytes: Uint8Array): KeyPackage => {
  const m = unwrap(bytes);
  if (m.wireformat !== wireformats.mls_key_package) throw new Error('not a KeyPackage');
  return m.keyPackage;
};

export const encodeState = (s: ClientState) => encode(clientStateEncoder, s);

export function decodeState(bytes: Uint8Array): ClientState {
  const s = decode(clientStateDecoder, bytes);
  if (!s) throw new Error('not a group state');
  return s;
}

/** The current epoch's GroupInfo with the ratchet tree, for the server. */
async function groupInfoOf(state: ClientState): Promise<Uint8Array> {
  const info = await createGroupInfoWithExternalPubAndRatchetTree(state, [], await ciphersuite());
  return wrap({
    wireformat: wireformats.mls_group_info,
    version: protocolVersions.mls10,
    groupInfo: info,
  });
}

/** A new group of one device, for a channel's generation. */
export async function newGroup(
  ctx: MlsContext,
  device: DeviceKeys,
  channelId: string,
  generation = 0,
) {
  const [kp] = await keyPackages(device, 1);
  if (!kp) throw new Error('no KeyPackage');
  const state = await createGroup({
    context: ctx,
    groupId: encoder.encode(groupIdOf(channelId, generation)),
    keyPackage: keyPackageOf(kp.public),
    privateKeyPackage: decode(privateKeyPackageDecoder, kp.private) as PrivateKeyPackage,
  });
  return { state, groupInfo: await groupInfoOf(state) };
}

/** A commit made from a state, with what the server needs of it. */
export interface Made {
  state: ClientState;
  commit: Uint8Array;
  groupInfo: Uint8Array;
  welcome?: Uint8Array;
}

/** A commit not yet taken by the server: the state for either answer,
 * and the secrets each leaves behind. Its secrets are erased only once the
 * server answered (settle): a commit the server stored but did not
 * confirm (a 500, a lost answer) is still the group's next epoch. */
export interface Pending extends Made {
  rejected: ClientState;
  consumed: Uint8Array[];
  consumedOnReject: Uint8Array[];
}

/** The state after the server's answer, erasing what the other used. */
export function settle(p: Pending, taken: boolean): ClientState {
  (taken ? p.consumed : p.consumedOnReject).forEach(zeroOutUint8Array);
  return taken ? p.state : p.rejected;
}

/** A commit that adds devices by their KeyPackages and removes leaves. */
export async function commit(
  ctx: MlsContext,
  state: ClientState,
  add: Uint8Array[],
  removeLeaves: number[],
): Promise<Pending> {
  const proposals: Proposal[] = [
    ...add.map((kp): Proposal => ({
      proposalType: defaultProposalTypes.add,
      add: { keyPackage: keyPackageOf(kp) },
    })),
    ...removeLeaves.map((leaf): Proposal => ({
      proposalType: defaultProposalTypes.remove,
      remove: { removed: leaf },
    })),
  ];
  const r = await createCommit({
    context: ctx,
    state,
    extraProposals: proposals,
    ratchetTreeExtension: true,
  });
  return {
    state: r.newState,
    rejected: r.newStateOnReject,
    consumed: r.consumed,
    consumedOnReject: r.consumedOnReject,
    commit: wrap(r.commit),
    groupInfo: await groupInfoOf(r.newState),
    ...(r.welcome ? { welcome: wrap(r.welcome) } : {}),
  };
}

/** Joins a group by a welcome with the matching KeyPackage. */
export async function joinByWelcome(ctx: MlsContext, welcome: Uint8Array, kp: NewKeyPackage) {
  const m = unwrap(welcome);
  if (m.wireformat !== wireformats.mls_welcome) throw new Error('not a welcome');
  // Joining verifies the welcome's GroupInfo against its signer's leaf key;
  // the key it verifies with names the member who made the welcome, which
  // ts-mls keeps nowhere else.
  let signer: Uint8Array | undefined;
  const sig = ctx.cipherSuite.signature;
  const signature = {
    ...sig,
    verify: async (key: Uint8Array, message: Uint8Array, s: Uint8Array) => {
      const ok = await sig.verify(key, message, s);
      if (ok && signsGroupInfo(message)) signer = key;
      return ok;
    },
  };
  const state = await joinGroup({
    context: { ...ctx, cipherSuite: { ...ctx.cipherSuite, signature } },
    welcome: m.welcome,
    keyPackage: keyPackageOf(kp.public),
    privateKeys: decode(privateKeyPackageDecoder, kp.private) as PrivateKeyPackage,
  });
  return { state, signer };
}

/** The signed content of a GroupInfo (RFC 9420, section 5.1.2): its label
 * "MLS 1.0 GroupInfoTBS" as variable-length bytes, then the content. */
const groupInfoLabel = new TextEncoder().encode('MLS 1.0 GroupInfoTBS');
const signsGroupInfo = (message: Uint8Array) =>
  message[0] === groupInfoLabel.length && groupInfoLabel.every((b, i) => message[i + 1] === b);

/** Joins a group by itself from its GroupInfo (an external commit). */
export async function joinExternally(
  ctx: MlsContext,
  device: DeviceKeys,
  groupInfo: Uint8Array,
): Promise<Made> {
  const m = unwrap(groupInfo);
  if (m.wireformat !== wireformats.mls_group_info) throw new Error('not a GroupInfo');
  const [kp] = await keyPackages(device, 1);
  if (!kp) throw new Error('no KeyPackage');
  // A device whose leaf is in the tree already (its state left the
  // group's chain) replaces it; the tree, not the server, says so.
  const join = (resync: boolean) =>
    joinGroupExternal({
      context: ctx,
      groupInfo: m.groupInfo,
      keyPackage: keyPackageOf(kp.public),
      privateKeys: decode(privateKeyPackageDecoder, kp.private) as PrivateKeyPackage,
      resync,
    });
  const r = await join(true).catch(() => join(false));
  return { state: r.newState, commit: wrap(r.commit), groupInfo: await groupInfoOf(r.newState) };
}

/** A processed commit: the new state and the leaf that committed, which
 * for a device that joined by itself is its new leaf, or undefined. */
export interface Processed {
  state: ClientState;
  committer: number | undefined;
}

/** Processes another device's commit; it throws for anything but a commit
 * of the state's epoch. */
export async function processCommit(
  ctx: MlsContext,
  state: ClientState,
  bytes: Uint8Array,
): Promise<Processed> {
  if (commitEpoch(bytes) !== epoch(state)) throw new Error('not a commit of this epoch');
  let seen: { committer: number | undefined } | undefined;
  const r = await processMessage({
    context: ctx,
    state,
    message: unwrap(bytes) as Parameters<typeof processMessage>[0]['message'],
    callback: (incoming) => {
      if (incoming.kind === 'commit') seen = { committer: incoming.senderLeafIndex };
      return 'accept';
    },
  });
  if (r.kind !== 'newState' || !seen) throw new Error('not a commit');
  r.consumed.forEach(zeroOutUint8Array);
  return { state: r.newState, committer: seen.committer };
}

/** An application message's ciphertext. */
export async function encrypt(ctx: MlsContext, state: ClientState, plain: Uint8Array) {
  const r = await createApplicationMessage({ context: ctx, state, message: plain });
  r.consumed.forEach(zeroOutUint8Array);
  return { state: r.newState, ciphertext: wrap(r.message) };
}

/** Opens an application message, with the leaf that sent it. */
export async function decrypt(ctx: MlsContext, state: ClientState, ciphertext: Uint8Array) {
  const m = unwrap(ciphertext);
  if (m.wireformat !== wireformats.mls_private_message)
    throw new Error('not an application message');
  const r = await processMessage({ context: ctx, state, message: m });
  if (r.kind !== 'applicationMessage') throw new Error('not an application message');
  r.consumed.forEach(zeroOutUint8Array);
  return { state: r.newState, plain: r.message, sender: r.senderLeafIndex };
}

/** A leaf of a group: its index and the device it names. */
export interface Leaf {
  leaf: number;
  userId: string;
  deviceId: string;
  signatureKey: Uint8Array;
}

/** The group's leaves: index and who each names. */
export function leaves(state: ClientState) {
  const out: Leaf[] = [];
  state.ratchetTree.forEach((node, i) => {
    if (i % 2 !== 0 || node?.nodeType !== 1) return;
    const who = credentialOwner(node.leaf.credential);
    if (who) out.push({ leaf: i / 2, ...who, signatureKey: node.leaf.signaturePublicKey });
  });
  return out;
}

export const epoch = (state: ClientState) => state.groupContext.epoch;
export const removed = (state: ClientState) => state.groupActiveState.kind === 'removedFromGroup';

/** The channel a group state belongs to, by its group id. */
export const groupChannel = (state: ClientState) => groupOfId(state.groupContext.groupId).channelId;

/** The channel's generation a group state is of. */
export const groupGeneration = (state: ClientState) =>
  groupOfId(state.groupContext.groupId).generation;

/** The epoch a GroupInfo is of; undefined for bytes that are none. */
export const groupInfoEpoch = (groupInfo: Uint8Array) => groupInfoContext(groupInfo)?.epoch;

/** Whether a GroupInfo states exactly the state's group context: the same
 * group, epoch, tree and transcript, so the same chain of commits. */
export function sameContext(groupInfo: Uint8Array, state: ClientState): boolean {
  const stated = groupInfoContext(groupInfo);
  const mine = state.groupContext;
  const same = (x: Uint8Array, y: Uint8Array) =>
    x.length === y.length && x.every((v, i) => v === y[i]);
  return (
    stated !== undefined &&
    stated.epoch === mine.epoch &&
    same(stated.groupId, mine.groupId) &&
    same(stated.treeHash, mine.treeHash) &&
    same(stated.confirmedTranscriptHash, mine.confirmedTranscriptHash)
  );
}
