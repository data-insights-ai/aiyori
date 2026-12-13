// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { me } from '../../chat/mocks/chatState';
import { http } from '../../../mocks/http';
import { mockRealtime } from '../../../mocks/realtime';

type Host = components['schemas']['InternalHost'];

// The internal hosts as the server keeps them: an entry is a host and a
// port, `ci.internal:8443` or `[fd12::1]:80`; a bare name is refused.

const state = { hosts: [] as Host[] };

/** Starts the list over with the demo's deploy host. */
export function resetHostsMock() {
  state.hosts = [
    {
      host: 'deploy.internal.example.org',
      port: 8443,
      createdBy: me(),
      createdAt: '2026-11-01T09:00:00Z',
    },
  ];
}
resetHostsMock();

const entryPattern = /^(?:\[([0-9a-f:.]+)\]|([a-z0-9.-]+)):(\d{1,5})$/;

/** The host and port an entry names, or undefined when it is no entry. */
function parseEntry(entry: string): { host: string; port: number } | undefined {
  const found = entryPattern.exec(entry.toLowerCase());
  const host = found?.[1] ?? found?.[2];
  const port = Number(found?.[3]);
  if (host === undefined || !Number.isInteger(port) || port < 1 || port > 65535) return undefined;
  return { host, port };
}

/** Whether a host and port are listed, for the integrations mock. */
export function mockHostListed(host: string, port: number): boolean {
  return state.hosts.some((h) => h.host === host && h.port === port);
}

const invalid = {
  type: 'about:blank',
  title: 'Unprocessable Entity',
  status: 422,
  detail: 'Name a host and a port, such as ci.internal:8443.',
};

export const hostHandlers = [
  http.get('/workspace/internal-hosts', ({ response }) =>
    response(200).json({
      items: [...state.hosts].sort((a, b) => a.host.localeCompare(b.host) || a.port - b.port),
    }),
  ),
  http.put('/workspace/internal-hosts/{host}', ({ params, response }) => {
    const parsed = parseEntry(params.host);
    if (!parsed) return response('default').json(invalid, { status: 422 });
    let entry = state.hosts.find((h) => h.host === parsed.host && h.port === parsed.port);
    if (!entry) {
      entry = { ...parsed, createdBy: me(), createdAt: new Date().toISOString() };
      state.hosts.push(entry);
    }
    mockRealtime.emit('directory', { type: 'hosts.changed' });
    return response(200).json(entry);
  }),
  http.delete('/workspace/internal-hosts/{host}', ({ params, response }) => {
    const parsed = parseEntry(params.host);
    if (!parsed) return response('default').json(invalid, { status: 422 });
    state.hosts = state.hosts.filter((h) => h.host !== parsed.host || h.port !== parsed.port);
    mockRealtime.emit('directory', { type: 'hosts.changed' });
    return response(204).empty();
  }),
];
