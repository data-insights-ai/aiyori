// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// What a sealed document stands on in the page: the server's operations,
// which order what they cannot read, and the crypto engine, whose failures
// read as the calls' do.
import { api } from '../../../api/client';
import { fail, ProblemError, Unreachable } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import type { EngineOps } from '../../encryption';
import type { SealedServer, StoredEntry } from '../sealed';

type Listed = components['schemas']['SealedDocumentEntry'];

const stored = ({ createdAt, ...entry }: Listed): StoredEntry => ({ ...entry, at: createdAt });

const at = (documentId: string) => ({ path: { documentId } });

export const serverOf = (documentId: string): SealedServer => ({
  about: async () => {
    const { data, error, response } = await api.GET('/channel-documents/{documentId}', {
      params: at(documentId),
    });
    if (error) fail(error, response);
    // One of an encrypted conversation always comes sealed.
    if (!data.sealed) throw new Error('the server lists this document as a plain one');
    return { version: data.version, ...data.sealed };
  },
  entries: async (after) => {
    const { data, error, response } = await api.GET(
      '/channel-documents/{documentId}/sealed-entries',
      { params: { ...at(documentId), query: { after, limit: 200 } } },
    );
    if (error) fail(error, response);
    return data.items.map(stored);
  },
  objections: async (version) => {
    const all: StoredEntry[] = [];
    let cursor: string | undefined;
    do {
      const { data, error, response } = await api.GET(
        '/channel-documents/{documentId}/objections',
        { params: { ...at(documentId), query: { version, ...(cursor && { cursor }) } } },
      );
      if (error) fail(error, response);
      all.push(...data.items.map(stored));
      cursor = data.nextCursor;
    } while (cursor);
    return all;
  },
  send: async (entry) => {
    const { data, error, response } = await api.POST(
      '/channel-documents/{documentId}/sealed-entries',
      { params: at(documentId), body: entry },
    );
    if (error) fail(error, response);
    return stored(data);
  },
});

/** An engine's error as the editor's session tells them apart: a refusal
 * of the server's; all else may pass (no connection, a group this device is
 * not in yet), so what was written waits and is tried again. */
function asCall(e: unknown): unknown {
  if (e instanceof ProblemError || e instanceof Unreachable) return e;
  if (e instanceof Error && e.name === 'Refused' && 'status' in e)
    return new ProblemError(
      Number(e.status),
      e.message,
      undefined,
      'type' in e && typeof e.type === 'string' ? e.type : undefined,
    );
  return new Unreachable(e);
}

/** The engine with its errors as the calls'. */
export const callsOf = (engine: EngineOps): EngineOps =>
  new Proxy(engine, {
    get: (target, op) => {
      const call = Reflect.get(target, op) as (...args: unknown[]) => Promise<unknown>;
      return (...args: unknown[]) =>
        call.apply(target, args).catch((e: unknown) => {
          throw asCall(e);
        });
    },
  });
