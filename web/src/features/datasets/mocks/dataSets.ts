// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { problemType } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { keysetPage } from '../../../mocks/keyset';
import { problem, versionStale } from '../../../mocks/problem';
import { mayPost } from '../../chat/mocks/channelSettings';
import { me } from '../../chat/mocks/chatState';
import {
  agreementOf,
  changed,
  channelOf,
  isReader,
  type Kept,
  keptOf,
  manages,
  mockDataSet,
  state,
  view,
  write,
  writes,
} from './state';

type Change = components['schemas']['DataSetChange'];
type Row = components['schemas']['DataSetRow'];

/** Whether a change shows the rows to more people than before. */
function widens(k: Kept, body: Change): boolean {
  const before = k.dataSet;
  if (before.audience !== 'chosen') return false;
  if (body.audience === 'channel') return true;
  const { people, groups } = before.readers ?? { people: [], groups: [] };
  return (
    body.readers?.people.some((p) => !people.includes(p)) === true ||
    body.readers?.groups.some((g) => !groups.includes(g)) === true
  );
}

/** Changes a data set by the server's rule: widening keeps only the
 * caller's rows and workflows, and to own keeps none. */
function change(k: Kept, body: Change) {
  const more = widens(k, body);
  const own = body.audience === 'own' && k.dataSet.audience !== 'own';
  if (own) k.rows = [];
  if (more) k.rows = k.rows.filter((r) => r.writtenBy === me());
  const { keyColumn, source, readers, ...kept } = { ...k.dataSet, ...body };
  k.dataSet = {
    ...kept,
    ...(keyColumn && { keyColumn }),
    ...(kept.audience === 'own' && source && { source }),
    ...(kept.audience === 'chosen' && readers && { readers }),
    version: k.dataSet.version + 1,
    rowCount: k.rows.length,
    updatedAt: new Date().toISOString(),
    workflows: (kept.workflows ?? []).map((w) =>
      own || (more && w.ownerId !== me()) ? { ...w, attached: false } : w,
    ),
  };
  changed(k.dataSet);
}

/** What the tool of the setting own answers in the mock. */
const called = (k: Kept): Row[] => [
  {
    id: '0199f2c0-0000-7000-8000-000000000001',
    cells: Object.fromEntries(
      k.dataSet.columns.map((c) => [c.name, c.type === 'number' ? 1 : 'Design review']),
    ),
    writtenAt: new Date().toISOString(),
  },
];

export const dataSetHandlers = [
  http.get('/channels/{channelId}/data-sets', ({ params, query, response }) => {
    if (!channelOf(params.channelId))
      return response('default').json(problem(404), { status: 404 });
    const items = state.kept
      .filter((k) => k.dataSet.channelId === params.channelId && (isReader(k) || manages(k)))
      .map(view);
    const page = keysetPage(items, (d) => d.createdAt ?? '', query, {
      list: 'data-sets',
      desc: true,
    });
    if (!page) return response('default').json(problem(422), { status: 422 });
    return response(200).json(page);
  }),
  http.post('/channels/{channelId}/data-sets', async ({ params, request, response }) => {
    const c = channelOf(params.channelId);
    if (!c) return response('default').json(problem(404), { status: 404 });
    if (!mayPost(c)) return response('default').json(problem(403), { status: 403 });
    const body = await request.json();
    const full =
      state.kept.filter((k) => k.dataSet.channelId === c.id).length >=
      state.policy.limits.perChannel;
    if (c.encrypted || c.archived || full)
      return response('default').json(problem(409), { status: 409 });
    return response(201).json(view(mockDataSet(c.id, body)));
  }),
  http.get('/data-sets/{dataSetId}', ({ params, response }) => {
    const k = keptOf(params.dataSetId);
    if (!k) return response('default').json(problem(404), { status: 404 });
    return response(200).json(view(k));
  }),
  http.patch('/data-sets/{dataSetId}', async ({ params, request, response }) => {
    const k = keptOf(params.dataSetId);
    if (!k) return response('default').json(problem(404), { status: 404 });
    if (!manages(k)) return response('default').json(problem(403), { status: 403 });
    const body = await request.json();
    if (body.version !== k.dataSet.version)
      return response('default').json(versionStale(), { status: 409 });
    change(k, body);
    return response(200).json(view(k));
  }),
  http.delete('/data-sets/{dataSetId}', ({ params, response }) => {
    const k = keptOf(params.dataSetId);
    if (!k) return response('default').json(problem(404), { status: 404 });
    if (!manages(k)) return response('default').json(problem(403), { status: 403 });
    state.kept = state.kept.filter((x) => x !== k);
    changed(k.dataSet);
    return response(204).empty();
  }),
  http.get('/data-sets/{dataSetId}/rows', ({ params, query, response }) => {
    const k = keptOf(params.dataSetId);
    if (!k) return response('default').json(problem(404), { status: 404 });
    if (!isReader(k)) return response('default').json(problem(403), { status: 403 });
    if (k.dataSet.audience === 'own') {
      if (view(k).state !== 'ready')
        return response('default').json(
          { type: problemType('data-set-agreement'), title: 'Agreement needed', status: 409 },
          { status: 409 },
        );
      return response(200).json({ items: called(k) });
    }
    const page = keysetPage(k.rows, () => '', query, { list: 'data-set-rows', desc: true });
    if (!page) return response('default').json(problem(422), { status: 422 });
    return response(200).json(page);
  }),
  http.post('/data-sets/{dataSetId}/rows', async ({ params, request, response }) => {
    const k = keptOf(params.dataSetId);
    if (!k) return response('default').json(problem(404), { status: 404 });
    if (!writes(k)) return response('default').json(problem(403), { status: 403 });
    if (k.dataSet.audience === 'own')
      return response('default').json(problem(409), { status: 409 });
    const { rows } = await request.json();
    write(k, rows);
    return response(200).json({ rows: rows.length, writtenAt: k.dataSet.writtenAt ?? '' });
  }),
  http.post('/data-sets/{dataSetId}/source-agreement', async ({ params, request, response }) => {
    const k = keptOf(params.dataSetId);
    if (!k) return response('default').json(problem(404), { status: 404 });
    const body = await request.json();
    const now = k.dataSet.source;
    if (JSON.stringify([body.tool, body.arguments]) !== JSON.stringify([now?.tool, now?.arguments]))
      return response('default').json(versionStale(), { status: 409 });
    k.agreed.add(agreementOf(k.dataSet));
    return response(200).json(view(k));
  }),
  http.post(
    '/data-sets/{dataSetId}/workflows/{workflowId}/agreement',
    async ({ params, request, response }) => {
      const k = keptOf(params.dataSetId);
      if (!k) return response('default').json(problem(404), { status: 404 });
      const w = k.dataSet.workflows?.find((x) => x.workflowId === params.workflowId);
      if (!w) return response('default').json(problem(404), { status: 404 });
      if (!writes(k) || w.ownerId !== me())
        return response('default').json(problem(403), { status: 403 });
      if ((await request.json()).version !== k.dataSet.version)
        return response('default').json(versionStale(), { status: 409 });
      k.dataSet = {
        ...k.dataSet,
        workflows: (k.dataSet.workflows ?? []).map((x) => (x === w ? { ...x, attached: true } : x)),
      };
      changed(k.dataSet);
      return response(200).json(view(k));
    },
  ),
];
