// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { keysetPage } from '../../../mocks/keyset';
import { problem } from '../../../mocks/problem';

type Proposal = components['schemas']['Proposal'];

/** What a kind's decision answers: the outcome's details, or a problem
 * with its status. */
export type Decided = { details: Record<string, unknown> } | { status: number; body?: object };

/** A feature's proposals in the mock, as its module keeps them on the
 * server: its mocks add one with addProposalSource, and the /proposals
 * handlers ask each (as notify asks the modules). */
export interface ProposalSource {
  kinds: readonly string[];
  /** The person's proposals of the source, any order. */
  list: () => Proposal[];
  /** One by its id as getProposal gives it, when it has more than its
   * line in the list (a skill's files), or is decided though it waits no
   * more (a record entry in effect). */
  one?: (id: string) => Proposal | undefined;
  accept: (p: Proposal, edits: Record<string, unknown> | undefined) => Decided | Promise<Decided>;
  reject: (p: Proposal) => Decided | undefined;
}

const sources: ProposalSource[] = [];

/** Adds a feature's proposals to the mock's list; a second add of the same
 * kinds replaces the first (a module loaded again). */
export function addProposalSource(source: ProposalSource) {
  const i = sources.findIndex((s) => s.kinds.join() === source.kinds.join());
  if (i < 0) sources.push(source);
  else sources[i] = source;
}

const all = () => sources.flatMap((s) => s.list().map((p) => ({ p, s })));
function find(id: string) {
  for (const s of sources) {
    const p = s.one ? s.one(id) : s.list().find((x) => x.id === id);
    if (p) return { p, s };
  }
  return undefined;
}

/** A problem with its status, which the contract types per status. */
const failed = (status: number, body?: object) =>
  new Response(JSON.stringify(body ?? problem(status)), {
    status,
    headers: { 'Content-Type': 'application/problem+json' },
  });

// The proposals mock: every source's, oldest first; a decision goes to
// the source that keeps it, a workflow's question (not decidable) is 409.
export const proposalHandlers = [
  http.get('/proposals', ({ query, response }) => {
    const kind = query.get('kind');
    const channelId = query.get('channelId');
    const items = all()
      .map((x) => x.p)
      .filter((p) => (!kind || p.kind === kind) && (!channelId || p.channelId === channelId));
    const page = keysetPage(items, (p) => p.createdAt, query, { list: 'proposals' });
    return page
      ? response(200).json(page)
      : response('default').json(problem(422), { status: 422 });
  }),
  http.get('/proposals/{proposalId}', ({ params, response }) => {
    const found = find(params.proposalId);
    return found
      ? response(200).json(found.p)
      : response('default').json(problem(404), { status: 404 });
  }),
  http.post('/proposals/{proposalId}/acceptance', async ({ params, request, response }) => {
    const found = find(params.proposalId);
    if (!found) return response('default').json(problem(404), { status: 404 });
    if (!found.p.decidable) return response('default').json(problem(409), { status: 409 });
    const body = (await request.json().catch(() => ({}))) as { edits?: Record<string, unknown> };
    const d = await found.s.accept(found.p, body.edits);
    if ('status' in d) return response.untyped(failed(d.status, d.body));
    return response(200).json({ kind: found.p.kind, details: d.details });
  }),
  http.post('/proposals/{proposalId}/rejection', ({ params, response }) => {
    const found = find(params.proposalId);
    if (!found) return response('default').json(problem(404), { status: 404 });
    if (!found.p.decidable) return response('default').json(problem(409), { status: 409 });
    const d = found.s.reject(found.p);
    if (d && 'status' in d) return response.untyped(failed(d.status, d.body));
    return response(204).empty();
  }),
];
