// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import { me } from '../../chat/mocks/chatState';
import { documentOf, type Kept, mayWrite, schema, stored } from './documents';
import { snapshotsOf } from './sealed';

/** Keeps the text as it is now, as the server does once edits pause. The
 * mock has no clock for that: whoever asks for the versions finds it. */
function keep(k: Kept) {
  const last = k.versions.at(-1);
  if (k.document.version === (last?.version ?? 0)) return;
  if (JSON.stringify(last?.content) === JSON.stringify(k.content)) return;
  const since = k.commits.filter((c) => c.version > (last?.version ?? 0));
  k.versions.push({
    version: k.document.version,
    authors: [...new Set(since.flatMap((c) => c.by ?? []))],
    createdAt: k.document.updatedAt,
    content: k.content,
  });
}

export const versionHandlers = [
  http.get('/channel-documents/{documentId}/versions', ({ params, response }) => {
    const k = documentOf(params.documentId);
    if (!k) return response('default').json(problem(404), { status: 404 });
    const snapshots = snapshotsOf(k.document.id);
    if (snapshots) return response(200).json({ items: snapshots.reverse() });
    keep(k);
    const items = k.versions.map(({ version, authors, createdAt }) => ({
      version,
      authors,
      createdAt,
    }));
    return response(200).json({ items: items.reverse() });
  }),
  http.get('/channel-documents/{documentId}/versions/{version}', ({ params, response }) => {
    const v = documentOf(params.documentId)?.versions.find(
      (x) => x.version === Number(params.version),
    );
    if (!v) return response('default').json(problem(404), { status: 404 });
    return response(200).json({ ...v, schema });
  }),
  http.post(
    '/channel-documents/{documentId}/versions/{version}/restore',
    async ({ params, response }) => {
      const k = documentOf(params.documentId);
      const v = k?.versions.find((x) => x.version === Number(params.version));
      if (!k || !v) return response('default').json(problem(404), { status: 404 });
      if (!mayWrite(k)) return response('default').json(problem(403), { status: 403 });
      keep(k);
      const { documentSchema } = await import('../schema');
      const now = documentSchema.nodeFromJSON(k.content);
      const old = documentSchema.nodeFromJSON(v.content);
      const from = now.content.findDiffStart(old.content);
      const end = now.content.findDiffEnd(old.content);
      if (from !== null && end) {
        const over = Math.max(0, from - Math.min(end.a, end.b));
        const slice = old.slice(from, end.b + over).toJSON() as Record<string, unknown>;
        const steps = [{ stepType: 'replace', from, to: end.a + over, slice }];
        const { version } = k.document;
        await stored(k, { version, ref: crypto.randomUUID(), schema, steps }, me());
      }
      return response(200).json(k.document);
    },
  ),
];
