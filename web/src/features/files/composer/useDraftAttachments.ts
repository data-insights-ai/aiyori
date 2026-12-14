// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef, useState } from 'react';

import { ProblemError } from '../../../api/problem';
import { plainOnly } from '../../chat';
import { slot } from '../../slots';
import { type Attachment, uploadFile, useDeleteUpload, useUploadLimits } from '../queries';

/** A file on its way into a message: uploading, uploaded, or refused. */
export interface DraftFile {
  key: string;
  name: string;
  size: number;
  status: 'uploading' | 'ready' | 'tooLarge' | 'failed';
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
  /** Forgets the files after they were sent. */
  clear: () => void;
}

let nextKey = 0;

const counts = (f: DraftFile) => f.status === 'uploading' || f.status === 'ready';

/** The files of one composer: uploaded as soon as they are chosen, attached on send. */
export function useDraftAttachments(channelId: string, sealed = false): Draft {
  const [files, setFiles] = useState<DraftFile[]>([]);
  const [tooMany, setTooMany] = useState(false);
  // Files taken out while still uploading; their upload is deleted once it lands.
  const removed = useRef(new Set<string>());
  const deleteUpload = useDeleteUpload();
  const limits = useUploadLimits();
  const client = useQueryClient();
  // An upload the draft lets go: deleted, and in an encrypted channel its
  // key dropped too, so the page keeps no key of a file it will not send.
  const drop = (uploadId: string) => {
    deleteUpload.mutate(uploadId);
    if (sealed) slot('sealing')[0]?.forget(uploadId);
  };
  // A draft that goes unsent (the composer closes) drops its files' keys.
  const held = useRef<string[]>([]);
  useEffect(() => {
    held.current = files.flatMap((f) => (f.attachment ? [f.attachment.id] : []));
  }, [files]);
  useEffect(() => {
    const ids = held;
    return () => {
      if (sealed) for (const id of ids.current) slot('sealing')[0]?.forget(id);
    };
  }, [sealed]);
  const update = (key: string, change: Partial<DraftFile>) => {
    setFiles((all) => all.map((f) => (f.key === key ? { ...f, ...change } : f)));
  };

  const upload = (key: string, file: File) => {
    const send = (f: File) => uploadFile(channelId, f, limits.maxSize);
    const sealing = slot('sealing')[0];
    // In an encrypted channel a file goes up only encrypted (ADR 0006); the
    // size is checked here on the file, and as it goes on the encrypted
    // file, which is a little larger (uploadFile).
    // A plain upload names the file to the server: only into a plain channel.
    const uploading = !sealed
      ? plainOnly(client, channelId).then(() => send(file))
      : file.size > limits.maxSize
        ? Promise.reject(new ProblemError(413, 'Content Too Large'))
        : sealing
          ? sealing.upload(channelId, file, send)
          : Promise.reject(new Error('end-to-end encryption is not installed'));
    uploading.then(
      (attachment) => {
        if (removed.current.delete(key)) drop(attachment.id);
        else update(key, { status: 'ready', attachment });
      },
      (error: unknown) => {
        removed.current.delete(key);
        const tooLarge = error instanceof ProblemError && error.status === 413;
        update(key, { status: tooLarge ? 'tooLarge' : 'failed' });
      },
    );
  };

  const add = (chosen: FileList | File[]) => {
    const room = limits.maxFiles - files.filter(counts).length;
    const taken = Array.from(chosen).slice(0, Math.max(room, 0));
    setTooMany(taken.length < chosen.length);
    for (const file of taken) {
      nextKey += 1;
      const key = `draft-${nextKey.toString()}`;
      setFiles((all) => [...all, { key, name: file.name, size: file.size, status: 'uploading' }]);
      upload(key, file);
    }
  };

  return {
    files,
    ids: files.flatMap((f) => (f.status === 'ready' && f.attachment ? [f.attachment.id] : [])),
    uploading: files.some((f) => f.status === 'uploading'),
    tooMany,
    maxFiles: limits.maxFiles,
    add,
    remove: (key) => {
      const file = files.find((f) => f.key === key);
      if (file?.attachment) drop(file.attachment.id);
      else if (file?.status === 'uploading') removed.current.add(key);
      setFiles((all) => all.filter((f) => f.key !== key));
      setTooMany(false);
    },
    clear: () => {
      setFiles([]);
      setTooMany(false);
    },
  };
}
