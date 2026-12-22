// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { queryOptions, useMutation } from '@tanstack/react-query';

import { api, rawBody } from '../../api/client';
import { fail, ProblemError } from '../../api/problem';
import type { components } from '../../api/schema.gen';
import { useWorkspaceSettings } from '../workspace';
import { quietChange } from '../../ui/failedChanges';

export type Attachment = components['schemas']['Attachment'];

// attachment.scanned (realtime.ts) makes a file's record stale.
export const attachmentKeys = {
  one: (id: string) => ['files', 'attachment', id] as const,
};

/** A file's record (getAttachment), for an upload whose malware scan the
 * composer waits for. */
export const attachmentQuery = (id: string) =>
  queryOptions({
    queryKey: attachmentKeys.one(id),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/attachments/{attachmentId}', {
        params: { path: { attachmentId: id } },
      });
      if (error) fail(error, response);
      return data;
    },
  });

/** Why nobody checked a ready file for malware, for the reader to know
 * before a download; undefined for a file checked clean, or one stored
 * while no scanner was set up. */
export function unchecked(a: Attachment): 'tooLarge' | 'encrypted' | 'unavailable' | undefined {
  if (a.state !== 'ready') return undefined;
  return a.scan === 'tooLarge' || a.scan === 'encrypted' || a.scan === 'unavailable'
    ? a.scan
    : undefined;
}

/** What one file and one message may hold: the workspace's limits
 * (getWorkspaceSettings); larger files are refused here already. */
export interface UploadLimits {
  maxSize: number;
  maxFiles: number;
}

/** The workspace's upload limits; the server's bounds (chat.MaxAttachmentSize,
 * MaxAttachments) until the settings load, which the server enforces anyway. */
export function useUploadLimits(): UploadLimits {
  const settings = useWorkspaceSettings().data;
  return {
    maxSize: settings?.maxUploadSize ?? 25 * 1024 * 1024,
    maxFiles: settings?.maxAttachmentsPerMessage ?? 10,
  };
}

/** Where a file is downloaded; the API checks who may read it. */
export function contentUrl(attachmentId: string): string {
  return `/api/v1/attachments/${attachmentId}/content`;
}

/** Where an image's thumbnail is downloaded, for a file whose
 * `thumbnail` the server made (at most 480 px on its longer side). */
export function thumbnailUrl(attachmentId: string): string {
  return `/api/v1/attachments/${attachmentId}/thumbnail`;
}

/** A file's bytes, for the page to show or decrypt them itself. */
export async function fetchContent(
  attachmentId: string,
  signal?: AbortSignal,
): Promise<Uint8Array> {
  const { data, error, response } = await api.GET('/attachments/{attachmentId}/content', {
    params: { path: { attachmentId } },
    parseAs: 'arrayBuffer',
    ...(signal ? { signal } : {}),
  });
  if (error) fail(error, response);
  return new Uint8Array(data);
}

/** Uploads one file to a channel; the result is attached when the message
 * is sent. It ends with `account` (accountSignal). */
export async function uploadFile(
  channelId: string,
  file: File,
  maxSize: number,
  account: AbortSignal,
): Promise<Attachment> {
  account.throwIfAborted();
  if (file.size > maxSize) throw new ProblemError(413, 'Content Too Large');
  const { data, error, response } = await api.POST('/channels/{channelId}/attachments', {
    params: { path: { channelId }, query: { name: file.name } },
    ...rawBody(file),
    signal: account,
  });
  if (error) fail(error, response);
  account.throwIfAborted();
  return data;
}

/** Removes an upload the person took out of the composer again. */
export function useDeleteUpload() {
  return useMutation({
    meta: quietChange,
    mutationFn: async (attachmentId: string) => {
      const { error, response } = await api.DELETE('/attachments/{attachmentId}', {
        params: { path: { attachmentId } },
      });
      if (error) fail(error, response);
    },
  });
}
