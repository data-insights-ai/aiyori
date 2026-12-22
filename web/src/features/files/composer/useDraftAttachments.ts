// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type QueryClient, useQueries, useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';

import { ProblemError } from '../../../api/problem';
import { plainOnly } from '../../chat';
import { accountSignal } from '../../identity';
import { slot } from '../../slots';
import { readKept, useKeptState, writeKept } from '../../../ui/keptState';
import {
  type Attachment,
  attachmentQuery,
  uploadFile,
  useDeleteUpload,
  useUploadLimits,
} from '../queries';

/** A file on its way into a message: uploading, uploaded, refused, or,
 * while the workspace scans for malware, being checked (it can be sent
 * meanwhile) or blocked (it cannot). One uploaded in plain before the
 * channel became encrypted cannot go either: only a file encrypted in this
 * page goes there (ADR 0006), so it is attached again. */
export interface DraftFile {
  key: string;
  name: string;
  size: number;
  status: 'uploading' | 'ready' | 'scanning' | 'blocked' | 'plain' | 'tooLarge' | 'failed';
  /** Whether it goes up encrypted. */
  sealed: boolean;
  attachment?: Attachment;
}

export interface Draft {
  files: DraftFile[];
  /** The uploads a message can attach now. */
  ids: string[];
  uploading: boolean;
  /** More files were chosen than one message holds; the rest were left out. */
  tooMany: boolean;
  /** How many files one message holds in this workspace. */
  maxFiles: number;
  add: (files: FileList | File[]) => void;
  remove: (key: string) => void;
  /** Forgets the files as they are sent. */
  clear: () => void;
  /** What brings the files back, before those chosen since, when the
   * message was not sent. */
  restore: () => () => void;
  /** A file here cannot go with the message: too large, failed, blocked, or
   * plain in an encrypted channel. */
  refused: boolean;
  /** The person tried to send with such a file (hold). */
  held: boolean;
  hold: () => void;
}

let nextKey = 0;

const counts = (f: DraftFile) =>
  f.status === 'uploading' || f.status === 'ready' || f.status === 'scanning';

/** The uploads a message can attach. */
const attachable = (files: DraftFile[]) =>
  files.flatMap((f) =>
    (f.status === 'ready' || f.status === 'scanning') && f.attachment ? [f.attachment.id] : [],
  );

const isTooLarge = (error: unknown) => error instanceof ProblemError && error.status === 413;

const noFiles: DraftFile[] = [];

/** The files kept at a place now: an upload may land once the composer is
 * gone, so it changes what is kept. */
const filesAt = (place: string) => (readKept(place) as DraftFile[] | undefined) ?? noFiles;

const keepFiles = (place: string, files: DraftFile[]) => {
  writeKept(place, files.length === 0 ? undefined : files);
};

/** The files with what the malware scanner said of each: uploads it still
 * checks are read again on attachment.scanned, never polled. */
function useScanned(files: DraftFile[]): DraftFile[] {
  const waiting = files.flatMap((f) =>
    f.status === 'ready' && f.attachment?.state === 'scanning' ? [f.attachment.id] : [],
  );
  const checked = useQueries({ queries: waiting.map((id) => attachmentQuery(id)) });
  const latest = new Map(checked.flatMap((q) => (q.data ? [[q.data.id, q.data] as const] : [])));
  return files.map((f) => withScan(f, latest));
}

/** A file as its upload stands now: an upload's latest record, which
 * attachment.scanned refetches, decides whether it is still being
 * checked or was blocked. */
function withScan(f: DraftFile, latest: Map<string, Attachment>): DraftFile {
  if (f.status !== 'ready' || !f.attachment) return f;
  const attachment = latest.get(f.attachment.id) ?? f.attachment;
  const status = attachment.state === 'ready' ? 'ready' : attachment.state;
  return { ...f, attachment, status };
}

/** A file as it stands in an encrypted channel, where one uploaded in
 * plain, before the channel was encrypted, cannot go. */
const withoutPlain = (f: DraftFile): DraftFile =>
  !f.sealed && f.attachment ? { ...f, status: 'plain' } : f;

/** In an encrypted channel a file goes up only encrypted (ADR 0006), as a
 * plain upload names it to the server. The size is checked here on the
 * file, and as it goes on the encrypted file, which is a little larger
 * (uploadFile). */
async function sealedUpload(
  channelId: string,
  file: File,
  maxSize: number,
  account: AbortSignal,
): Promise<Attachment> {
  if (file.size > maxSize) throw new ProblemError(413, 'Content Too Large');
  const sealing = slot('sealing')[0];
  if (!sealing) throw new Error('end-to-end encryption is not installed');
  return sealing.upload(channelId, file, (f) => uploadFile(channelId, f, maxSize, account));
}

/** Uploads a file to where the composer writes. */
async function uploadTo(
  client: QueryClient,
  to: { channelId: string; sealed: boolean; maxSize: number },
  file: File,
  account: AbortSignal,
): Promise<Attachment> {
  if (to.sealed) return sealedUpload(to.channelId, file, to.maxSize, account);
  await plainOnly(client, to.channelId);
  return uploadFile(to.channelId, file, to.maxSize, account);
}

/** The files of one composer: uploaded as soon as they are chosen, attached
 * on send, and kept by place while the person looks elsewhere, as the text
 * is. */
export function useDraftAttachments(
  channelId: string,
  threadRootId: string | undefined,
  sealed = false,
): Draft {
  const place = `files:${channelId}:${threadRootId ?? ''}`;
  const [files = noFiles] = useKeptState<DraftFile[]>(place);
  const setFiles = (change: (all: DraftFile[]) => DraftFile[]) => {
    keepFiles(place, change(filesAt(place)));
  };
  const [tooMany, setTooMany] = useState(false);
  const [held, setHeld] = useState(false);
  const deleteUpload = useDeleteUpload();
  const limits = useUploadLimits();
  const client = useQueryClient();
  // An upload the draft lets go: deleted, and in an encrypted channel its
  // key dropped too, so the page keeps no key of a file it will not send.
  const drop = (uploadId: string) => {
    deleteUpload.mutate(uploadId);
    if (sealed) slot('sealing')[0]?.forget(uploadId);
  };
  const update = (key: string, change: Partial<DraftFile>) => {
    setFiles((all) => all.map((f) => (f.key === key ? { ...f, ...change } : f)));
  };
  const upload = (key: string, file: File) => {
    const account = accountSignal();
    const to = { channelId, sealed, maxSize: limits.maxSize };
    uploadTo(client, to, file, account).then(
      (attachment) => {
        // Taken out while it was still uploading: the upload goes too.
        if (!filesAt(place).some((f) => f.key === key)) drop(attachment.id);
        else update(key, { status: 'ready', attachment });
      },
      (error: unknown) => {
        // Signed out meanwhile: it is nothing of the next account's.
        if (account.aborted) return;
        update(key, { status: isTooLarge(error) ? 'tooLarge' : 'failed' });
      },
    );
  };

  const add = (chosen: FileList | File[]) => {
    const room = limits.maxFiles - filesAt(place).filter(counts).length;
    const taken = Array.from(chosen).slice(0, Math.max(room, 0));
    setTooMany(taken.length < chosen.length);
    for (const file of taken) {
      nextKey += 1;
      const key = `draft-${nextKey.toString()}`;
      setFiles((all) => [
        ...all,
        { key, name: file.name, size: file.size, status: 'uploading', sealed },
      ]);
      upload(key, file);
    }
  };

  const shown = useScanned(files).map((f) => (sealed ? withoutPlain(f) : f));
  const refused = shown.some((f) => !counts(f));

  return {
    files: shown,
    ids: attachable(shown),
    uploading: files.some((f) => f.status === 'uploading'),
    tooMany,
    maxFiles: limits.maxFiles,
    add,
    remove: (key) => {
      const file = files.find((f) => f.key === key);
      if (file?.attachment) drop(file.attachment.id);
      setFiles((all) => all.filter((f) => f.key !== key));
      setTooMany(false);
      setHeld(false);
    },
    clear: () => {
      setFiles(() => []);
      setTooMany(false);
    },
    restore: () => () => {
      setFiles((all) => [...files, ...all]);
    },
    refused,
    held: held && refused,
    hold: () => {
      setHeld(true);
    },
  };
}
