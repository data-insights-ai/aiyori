// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import { confirmedCallsMock } from './asks';
import { current, state } from './workflowState';

type Workflow = components['schemas']['Workflow'];

// What a workflow holds for its webhook trigger and its calls, as the
// integrations module keeps it for the server: a token and secret are
// shown once and never read back.

const held = new Map<string, { hook: boolean; bearers: Set<string>; confirmed: boolean }>();

function holding(id: string) {
  let h = held.get(id);
  if (!h) {
    h = { hook: false, bearers: new Set(), confirmed: true };
    held.set(id, h);
  }
  return h;
}

/** The URLs a definition's call steps and action URLs name, each once. */
function urlsOf(w: Workflow): string[] {
  const out = new Set<string>();
  const walk = (v: unknown) => {
    if (Array.isArray(v)) v.forEach(walk);
    else if (v !== null && typeof v === 'object') {
      const step = v as Record<string, unknown>;
      if (step.kind === 'call' && typeof step.url === 'string') out.add(step.url);
      if (typeof step.actionUrl === 'string') out.add(step.actionUrl);
      Object.values(step).forEach(walk);
    }
  };
  walk(w.definition);
  return [...out];
}

function endpointsOf(w: Workflow) {
  const h = holding(w.id);
  return {
    ...(h.hook ? { webhookUrl: `${location.origin}/api/v1/hooks/workflows/${w.id}` } : {}),
    calls: urlsOf(w).map((url) => ({ url, bearerTokenSet: h.bearers.has(url) })),
    version: w.version,
    callsConfirmed: h.confirmed,
  };
}

/** A workflow whose current version an API key wrote: its calls wait
 * until it is confirmed. */
export function unconfirmWorkflowMock(id: string) {
  holding(id).confirmed = false;
}

export function resetEndpointsMock() {
  held.clear();
}

const secret = () => crypto.randomUUID().replaceAll('-', '');

const managed = (id: string) => {
  const w = current().workflows.find((x) => x.id === id);
  if (!w) return { error: problem(404), status: 404 } as const;
  if (!state.manageable) return { error: problem(403), status: 403 } as const;
  return { w } as const;
};

export const workflowEndpointsHandlers = [
  http.get('/workflows/{workflowId}/endpoints', ({ params, response }) => {
    const m = managed(params.workflowId);
    if (!m.w) return response('default').json(m.error, { status: m.status });
    return response(200).json(endpointsOf(m.w));
  }),
  http.post('/workflows/{workflowId}/webhook-token', ({ params, response }) => {
    const m = managed(params.workflowId);
    if (!m.w) return response('default').json(m.error, { status: m.status });
    if ((m.w.definition as { trigger?: { kind?: string } }).trigger?.kind !== 'webhook')
      return response('default').json(problem(409, 'the workflow has no webhook trigger'), {
        status: 409,
      });
    holding(m.w.id).hook = true;
    const token = secret();
    const url = `${location.origin}/api/v1/hooks/workflows/${m.w.id}`;
    return response(200).json({ url: `${url}?token=${token}`, token });
  }),
  http.post('/workflows/{workflowId}/signing-secret', ({ params, response }) => {
    const m = managed(params.workflowId);
    if (!m.w) return response('default').json(m.error, { status: m.status });
    return response(200).json({ signingSecret: secret() });
  }),
  http.put('/workflows/{workflowId}/bearer-token', async ({ params, request, response }) => {
    const m = managed(params.workflowId);
    if (!m.w) return response('default').json(m.error, { status: m.status });
    const { url, bearerToken } = await request.json();
    if (!urlsOf(m.w).includes(url))
      return response('default').json(problem(422, 'url: a URL the workflow’s steps send to'), {
        status: 422,
      });
    const bearers = holding(m.w.id).bearers;
    if (bearerToken === '') bearers.delete(url);
    else bearers.add(url);
    return response(200).json(endpointsOf(m.w));
  }),
  http.post('/workflows/{workflowId}/confirm', async ({ params, request, response }) => {
    const m = managed(params.workflowId);
    if (!m.w) return response('default').json(m.error, { status: m.status });
    // The body is optional; the web app always names the version it shows.
    const body = await request.json().catch(() => undefined);
    const version = body?.version;
    if (version !== undefined && version !== m.w.version)
      return response('default').json(problem(409, 'it changed meanwhile'), { status: 409 });
    holding(m.w.id).confirmed = true;
    confirmedCallsMock(m.w.id);
    return response(200).json(m.w);
  }),
];
