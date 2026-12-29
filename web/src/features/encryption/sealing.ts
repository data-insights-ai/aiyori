// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Chat's and files' way into an end-to-end encrypted channel (the sealing
// slot): a file is encrypted before it is uploaded, under a name that says
// nothing, and its key, name and type go into the message that attaches
// it; the message itself is encrypted in the crypto worker (ADR 0006).
import { api } from '../../api/client';
import { Explained, fail } from '../../api/problem';
import type { components } from '../../api/schema.gen';
import { accountSignal, onForgetAccount } from '../identity';
import { ClockOff, Refused, type SealedFile, sealFile } from './crypto';
import { activeEngine } from './engineClient';

type Posted = Pick<components['schemas']['Message'], 'id' | 'threadRootId' | 'notAsked'>;

/** The keys of files sealed in this page and not sent yet, by upload. */
const sealed = new Map<string, SealedFile>();

/** Encrypts a file and hands it to send to upload. */
export async function upload<A extends { id: string }>(
  _channelId: string,
  file: File,
  send: (sealedFile: File) => Promise<A>,
): Promise<A> {
  const account = accountSignal();
  const { bytes, key } = await sealFile(new Uint8Array(await file.arrayBuffer()));
  const uploaded = await send(
    new File([new Uint8Array(bytes)], 'file', { type: 'application/octet-stream' }),
  );
  // Signed out meanwhile: its key is not the next account's.
  account.throwIfAborted();
  sealed.set(uploaded.id, {
    attachmentId: uploaded.id,
    key,
    name: file.name,
    type: file.type || 'application/octet-stream',
    size: file.size,
  });
  return uploaded;
}

// A draft keeps its files, and so their keys, while the person looks at
// another conversation; signing out drops both.
onForgetAccount(() => {
  sealed.clear();
});

/** Drops the key of a file the draft let go unsent. */
export function forget(uploadId: string) {
  sealed.delete(uploadId);
}

/** Who reads a channel's state again when a send finds this device out
 * of step with its group (onStalled). */
const stalled = new Set<(channelId: string) => void>();

/** Calls listener with the channel of each send that failed because this
 * device cannot write in the channel's group now: its state is stale, and
 * reading it again shows why without waiting for an event. */
export function onStalled(listener: (channelId: string) => void) {
  stalled.add(listener);
  return () => {
    stalled.delete(listener);
  };
}

/** A send's error, as the person reads it. */
export function explained(channelId: string, e: unknown) {
  if (e instanceof ClockOff) return new Explained('encryption.message.clockOff');
  if (e instanceof Error && (e.name === 'Stuck' || e.name === 'NotReady')) {
    for (const listener of stalled) listener(channelId);
    return new Explained('encryption.message.notInGroup');
  }
  return e;
}

type NewPoll = components['schemas']['NewPoll'];

/** The signing key of the anonymous poll written last, until it is posted:
 * one posted again after a lost answer goes with the key it had, and so as
 * the same message. */
let keyFor: { poll: string; key: components['schemas']['BallotKey'] } | undefined;

async function ballotKey(poll: string) {
  if (keyFor?.poll !== poll) {
    const { data, error, response } = await api.POST('/ballot-keys');
    if (error) fail(error, response);
    keyFor = { poll, key: data };
  }
  return keyFor.key;
}

/** A poll's options and whether a vote chooses several, sealed with its
 * question; in clear its modes and closesAt only (docs/explanation/documents-and-polls.md, "Polls,
 * sealed"). An anonymous one seals these too, with the key that signs its
 * tokens, so no server tells members of another. No reminder and no
 * recorded decision: the server reads neither. */
async function sealedPoll(channelId: string, question: string, poll: NewPoll | undefined) {
  if (!poll) return {};
  const votes = poll.votes ?? 'changeable';
  const content = { options: poll.options, multiple: poll.multiple ?? false };
  const { closesAt } = poll;
  if (poll.ballot !== 'anonymous')
    return {
      content: { poll: content },
      extra: { sealedPoll: { votes, ...(closesAt ? { closesAt } : {}) } },
    };
  if (closesAt === undefined) throw new Error('an anonymous sealed poll closes at a set time');
  const { id: keyId, publicKey } = await ballotKey(JSON.stringify([channelId, question, poll]));
  return {
    content: { poll: { ...content, anonymous: { publicKey, votes, closesAt } } },
    extra: { sealedPoll: { votes, closesAt, ballot: 'anonymous' as const, keyId } },
  };
}

/** Encrypts and posts a message with the files sealed for it; the lists
 * that show it read it from the server. Of the composer's choices only the
 * thread, the files and a poll go along: the others would be text the
 * server reads. */
export async function post(
  channelId: string,
  body: components['schemas']['NewMessage'],
): Promise<Posted> {
  const attachmentIds = body.attachmentIds ?? [];
  const files = attachmentIds.map((id) => sealed.get(id));
  if (files.some((f) => f === undefined)) throw new Explained('encryption.message.plainFile');
  const send = async () => {
    const poll = await sealedPoll(channelId, body.markdown, body.poll);
    return activeEngine().send(
      channelId,
      { text: body.markdown, files: files.flatMap((f) => (f ? [f] : [])), ...poll.content },
      {
        ...(body.threadRootId ? { threadRootId: body.threadRootId } : {}),
        ...(attachmentIds.length > 0 ? { attachmentIds } : {}),
        ...poll.extra,
      },
    );
  };
  const id = await send()
    .catch((e: unknown) => {
      const unsound = e instanceof Refused && e.status === 422 && body.poll?.ballot === 'anonymous';
      if (!unsound) throw e;
      // The key may have gone into a poll of another tab, or be too old:
      // once more with a new one.
      keyFor = undefined;
      return send();
    })
    .catch((e: unknown) => {
      if (e instanceof Refused) keyFor = undefined;
      throw explained(channelId, e);
    });
  keyFor = undefined;
  for (const a of attachmentIds) sealed.delete(a);
  return { id, ...(body.threadRootId ? { threadRootId: body.threadRootId } : {}) };
}
