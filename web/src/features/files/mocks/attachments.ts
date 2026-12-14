// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { mockAccounts } from '../../identity/mocks/identity';
import { problem } from '../../../mocks/problem';
import { mockRealtime } from '../../../mocks/realtime';

type Attachment = components['schemas']['Attachment'];

// Uploads for `pnpm dev:mock` and the tests, in memory. Like the server,
// the type comes from the first bytes, and only the four image types the
// browser shows safely are inline. The chat demo seeds two files here too.
const files = new Map<string, { attachment: Attachment; bytes: ArrayBuffer; uploader: string }>();
let next = 0;

const signatures: [string, number[]][] = [
  ['image/png', [0x89, 0x50, 0x4e, 0x47]],
  ['image/jpeg', [0xff, 0xd8, 0xff]],
  ['image/gif', [0x47, 0x49, 0x46, 0x38]],
  ['application/pdf', [0x25, 0x50, 0x44, 0x46, 0x2d]],
];

function detect(bytes: Uint8Array): string {
  for (const [type, signature] of signatures)
    if (signature.every((b, i) => bytes[i] === b)) return type;
  const riff = new TextDecoder().decode(bytes.slice(0, 12));
  if (riff.startsWith('RIFF') && riff.endsWith('WEBP')) return 'image/webp';
  return bytes.some((b) => b === 0) ? 'application/octet-stream' : 'text/plain';
}

const me = () => mockAccounts()[0]?.id ?? '';

// While a test turns scanning on, uploads wait for the scanner, which the
// test lets finish (mockScanned); the dev server scans nothing.
let scanning = false;

/** Makes the next uploads wait for the malware scanner; tests call it. */
export function mockScanUploads(on: boolean) {
  scanning = on;
}

/** Finishes the scan of an upload as the scanner would and tells its
 * uploader, or the readers of its message; tests call it. */
export function mockScanned(id: string, verdict: { infected: boolean; threat?: string }) {
  const file = files.get(id);
  if (!file) return;
  const { attachment } = file;
  attachment.state = verdict.infected ? 'blocked' : 'ready';
  attachment.scan = verdict.infected ? 'infected' : 'clean';
  if (verdict.threat) attachment.threat = verdict.threat;
  const event = { type: 'attachment.scanned', channelId: attachment.channelId, attachmentId: id };
  if (attachment.messageId)
    mockRealtime.emit(`channel:${attachment.channelId}`, {
      ...event,
      messageId: attachment.messageId,
    });
  else mockRealtime.emit(`user:${file.uploader}`, event);
}

/** An image's width and height from its header: PNG, GIF and JPEG. */
function imageSize(bytes: Uint8Array): { width: number; height: number } | undefined {
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  if (detect(bytes) === 'image/png' && bytes.length >= 24)
    return { width: view.getUint32(16), height: view.getUint32(20) };
  if (detect(bytes) === 'image/gif' && bytes.length >= 10)
    return { width: view.getUint16(6, true), height: view.getUint16(8, true) };
  if (detect(bytes) !== 'image/jpeg') return undefined;
  // The first start-of-frame marker (0xC0 to 0xCF but DHT, JPG and DAC) holds the size.
  for (let at = 2; at + 9 < bytes.length; at += 2 + view.getUint16(at + 2)) {
    const marker = bytes[at + 1] ?? 0;
    if (marker >= 0xc0 && marker <= 0xcf && ![0xc4, 0xc8, 0xcc].includes(marker))
      return { width: view.getUint16(at + 7), height: view.getUint16(at + 5) };
  }
  return undefined;
}

/** The thumbnail's size as the server makes it: the longer side at most
 * 480 pixels, never scaled up. The mock serves the original as the
 * thumbnail, which the page shows at this size. */
function thumbnailOf(bytes: Uint8Array): Attachment['thumbnail'] {
  const size = imageSize(bytes);
  if (!size || size.width < 1 || size.height < 1) return undefined;
  const longer = Math.max(size.width, size.height);
  if (longer <= 480) return size;
  const scaled = (n: number) => Math.max(1, Math.round((n * 480) / longer));
  return { width: scaled(size.width), height: scaled(size.height) };
}

/** Keeps an upload, not attached yet; the handler and the chat demo call it. */
export function mockUpload(
  channelId: string,
  name: string,
  bytes: ArrayBuffer,
  uploader: string = me(),
): Attachment {
  next += 1;
  const contentType = detect(new Uint8Array(bytes));
  const thumbnail = thumbnailOf(new Uint8Array(bytes));
  const attachment: Attachment = {
    id: `0193a5d0-0000-7000-a000-${next.toString().padStart(12, '0')}`,
    channelId,
    name,
    contentType,
    size: bytes.byteLength,
    ...(scanning ? { state: 'scanning', scan: 'pending' } : { state: 'ready' }),
    inline: contentType.startsWith('image/'),
    ...(thumbnail ? { thumbnail } : {}),
    createdAt: new Date().toISOString(),
  };
  files.set(attachment.id, { attachment, bytes, uploader });
  return attachment;
}

/** Attaches the caller's free uploads to a message, for the chat mock. */
export function mockAttach(ids: string[], channelId: string, messageId: string): Attachment[] {
  return ids.flatMap((id) => {
    const file = files.get(id);
    if (!file || file.attachment.channelId !== channelId || file.attachment.messageId) return [];
    file.attachment.messageId = messageId;
    return [file.attachment];
  });
}

/** The id of the last upload; tests call it. */
export function mockLastUpload(): string {
  return [...files.keys()].at(-1) ?? '';
}

/** How many uploads the mock holds, attached or not; tests call it. */
export function mockUploadCount(): number {
  return files.size;
}

/** Starts the uploads over; tests call it. */
export function resetAttachmentsMock() {
  files.clear();
  next = 0;
  scanning = false;
}

export const attachmentHandlers = [
  http.post('/channels/{channelId}/attachments', async ({ params, query, request, response }) => {
    const bytes = await request.arrayBuffer();
    return response(201).json(mockUpload(params.channelId, query.get('name'), bytes));
  }),
  http.get('/attachments/{attachmentId}', ({ params, response }) => {
    const file = files.get(params.attachmentId);
    if (!file || (!file.attachment.messageId && file.uploader !== me()))
      return response('default').json(problem(404), { status: 404 });
    return response(200).json(file.attachment);
  }),
  http.delete('/attachments/{attachmentId}', ({ params, response }) => {
    const file = files.get(params.attachmentId);
    if (!file || file.uploader !== me())
      return response('default').json(problem(404), { status: 404 });
    if (file.attachment.messageId) return response('default').json(problem(409), { status: 409 });
    files.delete(params.attachmentId);
    return response(204).empty();
  }),
  http.get('/attachments/{attachmentId}/thumbnail', ({ params, response }) => {
    const file = files.get(params.attachmentId);
    if (!file?.attachment.thumbnail) return response('default').json(problem(404), { status: 404 });
    return response.untyped(
      new Response(file.bytes, {
        headers: {
          'Content-Type': file.attachment.contentType === 'image/jpeg' ? 'image/jpeg' : 'image/png',
          'X-Content-Type-Options': 'nosniff',
          'Content-Security-Policy': "default-src 'none'; sandbox",
          'Cache-Control': 'private, max-age=300',
        },
      }),
    );
  }),
  http.get('/attachments/{attachmentId}/content', ({ params, response }) => {
    const file = files.get(params.attachmentId);
    if (!file) return response('default').json(problem(404), { status: 404 });
    if (file.attachment.state === 'blocked')
      return response('default').json(problem(403), { status: 403 });
    if (file.attachment.state !== 'ready')
      return response('default').json(problem(409), { status: 409 });
    const { attachment } = file;
    return response.untyped(
      new Response(file.bytes, {
        headers: {
          'Content-Type': attachment.contentType,
          'Content-Disposition': `${attachment.inline ? 'inline' : 'attachment'}; filename*=utf-8''${encodeURIComponent(attachment.name)}`,
          'X-Content-Type-Options': 'nosniff',
          'Content-Security-Policy': "default-src 'none'; sandbox",
          'Cache-Control': 'private, max-age=300',
        },
      }),
    );
  }),
];
