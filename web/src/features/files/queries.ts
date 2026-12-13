// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation } from '@tanstack/react-query';

import { api, rawBody } from '../../api/client';
import { fail, ProblemError } from '../../api/problem';
import type { components } from '../../api/schema.gen';
import { useWorkspaceSettings } from '../workspace';

export type Attachment = components['schemas']['Attachment'];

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

/** Uploads one file to a channel; the result is attached when the message is sent. */
export async function uploadFile(
  channelId: string,
  file: File,
  maxSize: number,
): Promise<Attachment> {
  if (file.size > maxSize) throw new ProblemError(413, 'Content Too Large');
  const { data, error, response } = await api.POST('/channels/{channelId}/attachments', {
    params: { path: { channelId }, query: { name: file.name } },
    ...rawBody(file),
  });
  if (error) fail(error, response);
  return data;
}

/** Removes an upload the person took out of the composer again. */
export function useDeleteUpload() {
  return useMutation({
    mutationFn: async (attachmentId: string) => {
      const { error, response } = await api.DELETE('/attachments/{attachmentId}', {
        params: { path: { attachmentId } },
      });
      if (error) fail(error, response);
    },
  });
}
