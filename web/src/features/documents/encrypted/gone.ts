// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { api } from '../../../api/client';
import { fail, problemType, serversProblem } from '../../../api/problem';
import type { EngineOps } from '../../encryption';
import { forgetSealed } from './openDocument';

/** Erases what this device keeps of a document once the server says it is
 * gone, to a member of its conversation: whoever was removed is told the
 * same of a document that is there, and keeps what the device has, as with
 * the messages. So the conversation is read after the document, and anew:
 * what the page has of it may be from before. */
export async function forgetGoneDocument(
  engine: EngineOps,
  of: { channelId: string; id: string },
): Promise<void> {
  const document = await api.GET('/channel-documents/{documentId}', {
    params: { path: { documentId: of.id } },
  });
  if (!document.error) return;
  const said = serversProblem(document.error, document.response);
  if (said?.type !== problemType('not-found')) fail(document.error, document.response);
  const channel = await api.GET('/channels/{channelId}', {
    params: { path: { channelId: of.channelId } },
  });
  if (channel.error && channel.response.status !== 404) fail(channel.error, channel.response);
  if (channel.data?.encrypted && channel.data.role !== undefined) forgetSealed(engine, of);
}
