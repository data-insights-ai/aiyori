// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// What the crypto worker does for the page (worker.ts): the person's keys,
// this device, its channels' messages and the local search. The page holds
// no identity, device, group or backup key; it gets text to show and hands
// text to send. It holds a file's key only from encrypting the file until
// the message carrying it is sent or the draft lets it go (sealing.ts), and
// while it opens a file to download.
import * as account from './account';
import type { Count, MyVote } from './anonymous';
import { fromBase64, toBase64 } from './bytes';
import type { Admitted, ListedBallot, ListedPoll } from './ballots';
import {
  type Backup,
  type ChannelState,
  Client,
  type Extra,
  type Kept,
  type Opened,
} from './client';
import type { EntryHead, KeptSnapshot, KeptText, OpenedEntry, SealedEntry } from './documents';
import { type Place, sweepEverySecret, sweepPollKeys } from './groups';
import type { Content } from './payload';
import { type Hit, search } from './messages';
import { BackupFull, Conflict, type Server } from './server';
import type { BackupState, Removal, Status } from './status';
import { type Store, getJson, putJson } from './store';
import { revoke } from './trust';

interface SavedBackup {
  key: string;
  generation: number;
  state: BackupState;
}

export class Engine {
  private client: Client | undefined;
  private backup: SavedBackup | undefined;
  private readonly ready: Promise<void>;

  constructor(
    private readonly server: Server,
    private readonly store: Store,
    private readonly userId: string,
  ) {
    this.ready = this.load();
  }

  private async load() {
    await sweepEverySecret(this.store);
    await sweepPollKeys(this.store);
    this.backup = await getJson<SavedBackup>(this.store, 'backup');
    this.client = await Client.open(this.server, this.store, this.backupHooks());
  }

  private backupKey(): account.BackupKey | undefined {
    const b = this.backup;
    return b && b.state !== 'stale'
      ? { key: fromBase64(b.key), generation: b.generation }
      : undefined;
  }

  private async setBackup(b: account.BackupKey | undefined, state: BackupState = 'ok') {
    this.backup = b && { key: toBase64(b.key), generation: b.generation, state };
    if (this.backup) await putJson(this.store, 'backup', this.backup);
    else await this.store.delete('backup');
  }

  /** Hands entries to the backup; a full or renewed backup is noted for
   * the page, and the message stays on this device. */
  private async toBackup(add: (b: account.BackupKey) => Promise<void>) {
    const b = this.backupKey();
    if (!b || this.backup?.state === 'full') return;
    try {
      await add(b);
    } catch (e) {
      if (e instanceof BackupFull) await this.setBackup(b, 'full');
      else if (e instanceof Conflict) await this.setBackup(b, 'stale');
      else throw e;
    }
  }

  /** The pins of the person's other devices; none while the backup key
   * is stale, until the person opens the backup again. */
  private async backedUpPins() {
    const b = this.backupKey();
    return b ? account.backedUpPins(this.server, b) : [];
  }

  private backupHooks(): Backup {
    return {
      message: (m: Kept) => this.toBackup((b) => account.remember(this.server, b, m)),
      ballot: (k) => this.toBackup((b) => account.rememberBallot(this.server, b, k)),
      document: (s) => this.toBackup((b) => account.rememberSnapshot(this.server, b, s)),
      pins: {
        read: () => this.backedUpPins(),
        write: (p) => this.toBackup((b) => account.rememberPins(this.server, b, p)),
      },
      people: {
        read: async (channelId) => {
          const b = this.backupKey();
          return b ? account.backedUpPeople(this.server, b, channelId) : [];
        },
        write: (channelId, p) =>
          this.toBackup((b) => account.rememberPeople(this.server, b, channelId, p)),
      },
    };
  }

  private async device(): Promise<Client> {
    await this.ready;
    if (!this.client) throw new Error('this device is not set up for encrypted channels');
    return this.client;
  }

  /** Removes this device for good, signed with the identity key from the
   * backup, before its store is deleted (signing out and forgetting the
   * device): none when the device holds no keys, revoked once the server
   * took the revocation. It does not revoke while the backup is not ok
   * (full or stale: messages may be kept only here) or holds no identity
   * key; the page then asks before it deletes anything. */
  async removeThisDevice(): Promise<Removal> {
    await this.ready;
    if (!this.client) return 'none';
    const b = this.backupKey();
    if (!b || this.backup?.state !== 'ok') return 'notRevoked';
    const identity = await account.identityOf(this.server, b);
    if (!identity) return 'notRevoked';
    const { deviceId, publicKey } = this.client.device;
    await this.server.removeDevice(
      deviceId,
      await revoke(identity.signKey, this.userId, publicKey),
    );
    return 'revoked';
  }

  async status(): Promise<Status> {
    await this.ready;
    const keys = (await this.server.keys()) !== undefined;
    return {
      keys,
      device: keys && this.client !== undefined,
      changed: (await this.client?.trust.changed()) ?? [],
      people: (await this.client?.trust.people(this.userId)) ?? [],
      backup: this.backup?.state ?? 'ok',
    };
  }

  private async enroll(opened: {
    identity: { signKey: Uint8Array; publicKey: Uint8Array };
    backup: account.BackupKey;
    name: string;
  }) {
    for (const k of await this.store.keys('')) await this.store.delete(k);
    await this.setBackup(opened.backup);
    this.client = await Client.enroll({
      server: this.server,
      store: this.store,
      userId: this.userId,
      identitySignKey: opened.identity.signKey,
      name: opened.name,
      backup: this.backupHooks(),
    });
    // The person's own key is pinned from the backup, never taken from
    // the server's roster.
    await this.client.trust.pinSelf(this.userId, opened.identity.publicKey);
  }

  /** Sets up the person's keys with this device, or with `reset` replaces
   * the ones they have; it returns the recovery code to show once. Without
   * `reset` keys that exist stay, and it fails (Conflict). */
  async setUp(prf: account.Prf, name: string, reset = false): Promise<string> {
    await this.ready;
    const k = await account.setUp(this.server, prf, reset);
    await this.enroll({ identity: k.identity, backup: k.backup, name });
    return k.code;
  }

  /** The PRF inputs of the person's passkeys, for the page to evaluate. */
  async prfInputs() {
    return account.prfInputs(this.server);
  }

  /** Opens the backup: on a new device it enrolls it with the history and
   * the pins; on this one, after another device renewed the backup key,
   * it takes the new key. */
  async recover(by: { code: string } | { prf: account.Prf }, name: string) {
    await this.ready;
    const opened = await account.recover(this.server, by);
    if (this.client && this.backup?.state === 'stale') {
      await this.setBackup(opened.backup);
      return;
    }
    await this.enroll({ ...opened, name });
    await this.client?.trust.restore(opened.pins);
    await this.client?.restore(opened.messages);
    await this.client?.ballots.restore(opened.ballots);
    await this.client?.documents.texts.restore(opened.snapshots);
  }

  private async rotated(r: Promise<{ code: string; backup: account.BackupKey }>) {
    const { code, backup } = await r;
    await this.setBackup(backup);
    return code;
  }

  /** A new recovery code and backup key, confirmed with a passkey that
   * then is the only one to open the backup. */
  async renewRecoveryCode(prf: account.Prf): Promise<string> {
    await this.device();
    const b = this.backupKey();
    if (!b) throw new Error('no backup key on this device');
    return this.rotated(account.rotate(this.server, b, prf));
  }

  async addPasskey(prf: account.Prf) {
    await this.device();
    const b = this.backupKey();
    if (!b) throw new Error('no backup key on this device');
    await account.addPasskey(this.server, b, prf);
  }

  /** Stops a passkey from opening the backup, with a new recovery code. */
  async removePasskey(credentialId: Uint8Array, prf: account.Prf): Promise<string> {
    await this.device();
    const b = this.backupKey();
    if (!b) throw new Error('no backup key on this device');
    return this.rotated(account.removePasskey(this.server, b, credentialId, prf));
  }

  /** Trusts the identity key a person changed to, by the fingerprint the
   * reader was shown (Status.changed) and compared with them. */
  async acceptIdentity(userId: string, fingerprint: string) {
    await (await this.device()).trust.accept(userId, fingerprint);
  }

  /** Marks a person's key compared, by the fingerprint the reader saw. */
  async verifyPerson(userId: string, fingerprint: string) {
    await (await this.device()).trust.verify(userId, fingerprint);
  }

  /** Where this device stands in a channel; undefined before its group
   * or without a device. */
  async channel(channelId: string): Promise<ChannelState | undefined> {
    await this.ready;
    return this.client?.channel(channelId);
  }

  /** Starts the channel's next encrypted group, on a member's action, when
   * the group cannot go on; the old group's messages stay readable here. */
  async resetChannel(channelId: string) {
    await (await this.device()).restart(channelId);
  }

  /** Adds a member to the channel's group, on the reader's action. */
  async invite(channelId: string, userId: string) {
    await (await this.device()).invite(channelId, userId);
  }

  /** Encrypts and posts; it returns the message's id. */
  async send(channelId: string, content: Content, extra: Extra) {
    return (await this.device()).send(channelId, content, extra);
  }

  /** Seals and casts this person's ballot on a sealed poll: the values of
   * the options chosen, replacing the earlier one where asked. */
  async castBallot(channelId: string, pollId: string, choice: string[], replace: boolean) {
    await (await this.device()).ballots.cast(channelId, pollId, choice, replace);
  }

  /** What this device counts of a sealed poll's listed ballots, in their
   * order; none opened without a device. */
  async openBallots(
    channelId: string,
    poll: ListedPoll,
    rows: ListedBallot[],
  ): Promise<Admitted[]> {
    await this.ready;
    if (!this.client) return rows.map(() => ({ state: 'unopened' }));
    return this.client.ballots.open(channelId, poll, rows);
  }

  /** Votes in an anonymous sealed poll, or changes the vote; the ballot
   * goes later (sendAnonymousBallots). Whether it asked for the token. */
  async voteAnonymously(channelId: string, pollId: string, choice: string[]) {
    return (await this.device()).anonymous.vote(channelId, pollId, choice);
  }

  /** Sends the anonymous ballots whose time came; when to ask again. */
  async sendAnonymousBallots(): Promise<number | undefined> {
    await this.ready;
    return this.client?.anonymous.send();
  }

  /** This device's vote in an anonymous sealed poll. */
  async myAnonymousVote(channelId: string, pollId: string): Promise<MyVote> {
    await this.ready;
    return this.client?.anonymous.mine(channelId, pollId) ?? { choice: [], state: 'cannot' };
  }

  /** The code of the anonymous sealed poll this device was shown. */
  async anonymousPollCode(channelId: string, pollId: string) {
    await this.ready;
    return this.client?.anonymous.code(channelId, pollId);
  }

  /** A closed anonymous sealed poll as this device counts it. */
  async countAnonymousBallots(channelId: string, pollId: string): Promise<Count> {
    await this.ready;
    return this.client?.anonymous.count(channelId, pollId) ?? { state: 'closed' };
  }

  /** Seals an entry of a sealed document in the group's epoch. */
  async sealEntry(channelId: string, head: EntryHead, plain: string): Promise<SealedEntry> {
    return (await this.device()).documents.seal(channelId, head, plain);
  }

  /** What this device makes of a sealed document's stored entries. */
  async openEntries(channelId: string, entries: readonly string[]): Promise<OpenedEntry[]> {
    return (await this.device()).documents.open(channelId, entries);
  }

  /** Where the channel's group is now. */
  async groupPlace(channelId: string): Promise<Place> {
    return (await this.device()).documents.place(channelId);
  }

  /** A sealed document's text as far as this device accepted it. */
  async documentText(channelId: string, documentId: string): Promise<KeptText | undefined> {
    await this.ready;
    return this.client?.documents.texts.text(channelId, documentId);
  }

  /** Keeps a text; false when this device has another entry under its
   * version. */
  async keepDocument(text: KeptText, line?: readonly string[]): Promise<boolean> {
    return (await this.device()).documents.texts.keep(text, line);
  }

  async keepSnapshot(snapshot: KeptSnapshot) {
    await (await this.device()).documents.texts.keepSnapshot(snapshot);
  }

  /** The snapshots this device opened, of those the server still lists. */
  async snapshots(channelId: string, documentId: string, listed: readonly number[]) {
    return (await this.device()).documents.texts.snapshots(channelId, documentId, listed);
  }

  async documentDraft(channelId: string, documentId: string, slot: string) {
    return (await this.device()).documents.texts.draft(channelId, documentId, slot);
  }

  async keepDocumentDraft(channelId: string, documentId: string, slot: string, draft?: string) {
    await (await this.device()).documents.texts.keepDraft(channelId, documentId, slot, draft);
  }

  /** Whether this device ever had a sealed document with this id. */
  async knowsDocument(documentId: string): Promise<boolean> {
    await this.ready;
    return (await this.client?.documents.texts.knows(documentId)) ?? false;
  }

  /** The sealed documents of a channel this device has anything of. */
  async keptDocuments(channelId: string): Promise<string[]> {
    await this.ready;
    return (await this.client?.documents.texts.kept(channelId)) ?? [];
  }

  /** Erases a deleted document's text and edits on this device. */
  async forgetDocument(channelId: string, documentId: string) {
    await this.ready;
    await this.client?.documents.texts.forget(channelId, documentId);
  }

  /** Opens a channel's messages (ciphertext in base64), oldest first. */
  async read(
    channelId: string,
    messages: { id: string; threadRootId?: string; ciphertext: string }[],
  ): Promise<Record<string, Opened>> {
    await this.ready;
    if (!this.client)
      return Object.fromEntries(messages.map((m) => [m.id, { state: 'notYet' } as const]));
    const opened = await this.client.read(
      channelId,
      messages.map((m) => ({ ...m, ciphertext: fromBase64(m.ciphertext) })),
    );
    return Object.fromEntries(opened);
  }

  /** The messages and sealed documents of this device that contain every
   * word of q. */
  async search(q: string, channelId?: string): Promise<Hit[]> {
    await this.ready;
    return search({ store: this.store, texts: this.client?.documents.texts }, q, channelId);
  }
}
