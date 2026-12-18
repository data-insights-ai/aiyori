// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { me } from './chatState';
import { sealedPollRefusal } from './sealedPollState';

type Channel = components['schemas']['Channel'];
type NewSealedPoll = components['schemas']['NewSealedPoll'];

// End-to-end encrypted channels in the mock, as the server takes them:
// ciphertext with its epoch only there, and only ciphertext there. The
// mock checks no epoch; the encryption feature's mock keeps the groups.

/** A new channel's options, as the server keeps them. */
export const channelOptions = (body: {
  kind: Channel['kind'];
  topic?: string;
  encrypted?: boolean;
}) => ({
  kind: body.kind,
  topic: body.topic ?? '',
  encrypted: body.encrypted ?? false,
});

/** 422 for a new encrypted channel that is not private, as the server. */
export const sealedChannel = (body: { kind: string; encrypted?: boolean }) =>
  body.encrypted && body.kind !== 'private' ? 422 : undefined;

/** What a sealed post keeps as the server does: the id its browser
 * chose, and the ciphertext. */
export const sealedParts = (body: { id?: string; ciphertext?: string }) => ({
  ...(body.id === undefined ? {} : { id: body.id }),
  ...(body.ciphertext === undefined ? {} : { ciphertext: body.ciphertext }),
});

/** The caller's message a retry of a sealed post names, which the server
 * answers again rather than posting twice. */
export function sealedRetry<M extends { authorId: string }>(
  id: string | undefined,
  find: (id: string) => M | undefined,
): M | undefined {
  const posted = id === undefined ? undefined : find(id);
  return posted?.authorId === me() ? posted : undefined;
}

/** The status the server answers a post or edit with, or undefined; a
 * sealed poll is held to its rules too. */
export function sealedRefusal(
  c: Channel,
  body: { markdown?: string; ciphertext?: string; epoch?: number; sealedPoll?: NewSealedPoll },
): 409 | 422 | undefined {
  if (sealedPollRefusal(body)) return 422;
  const sealed = body.ciphertext !== undefined;
  if (sealed !== (body.epoch !== undefined)) return 422;
  if (!c.encrypted) return sealed ? 422 : undefined;
  if (!sealed) return body.markdown === undefined ? undefined : 409;
  return (body.markdown ?? '').trim() === '' ? undefined : 422;
}

/** The status the server refuses an edit with, or undefined once the
 * message took the edit's ciphertext. */
export function sealedEdit(
  c: Channel | undefined,
  m: { ciphertext?: string },
  body: { markdown?: string; ciphertext?: string; epoch?: number },
): 409 | 422 | undefined {
  const refused = c && sealedRefusal(c, body);
  if (refused) return refused;
  if (body.ciphertext !== undefined) m.ciphertext = body.ciphertext;
  return undefined;
}
