// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { me } from '../../chat/mocks/chatState';
import { http } from '../../../mocks/http';
import { mockRealtime } from '../../../mocks/realtime';
import { pageInOrder } from '../../../mocks/keyset';

type Import = components['schemas']['Import'];
type ImportPerson = components['schemas']['ImportPerson'];

const noCounts: Import['counts'] = {
  people: 0,
  matched: 0,
  removed: 0,
  bots: 0,
  channels: 0,
  conversations: 0,
  messages: 0,
  reactions: 0,
  pins: 0,
  saved: 0,
  files: 0,
  emoji: 0,
  skipped: 0,
  unresolvedMentions: 0,
};

const state = { imports: [] as Import[], people: [] as ImportPerson[] };

/** The people of every mocked export: new ones, one without an address,
 * skipped, one whose name matches an account, offered as a match, and one
 * deactivated in Mattermost, in no team. */
function mockPeople(): ImportPerson[] {
  const person = { teams: ['acme'], deactivated: false, suggested: true, kept: false };
  return [
    {
      ...person,
      username: 'ghopper',
      displayName: 'Grace Hopper',
      email: 'g.hopper@old.example.org',
      action: 'new',
    },
    {
      ...person,
      username: 'newbie',
      displayName: 'Newbie',
      email: 'newbie@example.org',
      action: 'new',
    },
    { ...person, username: 'ghost', displayName: 'Ghost', action: 'skip' },
    {
      ...person,
      username: 'former',
      displayName: 'Former Colleague',
      email: 'former@old.example.org',
      teams: [],
      deactivated: true,
      action: 'new',
    },
    {
      ...person,
      username: 'creyes',
      displayName: 'Carla Reyes',
      email: 'c.reyes@old.example.org',
      action: 'new',
      match: {
        accountId: '0193a5d0-0000-7000-8000-000000000003',
        accountName: 'Carla Reyes',
        by: 'name',
      },
    },
  ];
}

/** The people as the admin last mapped them; tests read it. */
export function mockImportPeople(): readonly ImportPerson[] {
  return state.people;
}

/** Starts the mock with no imports, or with these; tests call it. */
export function resetImportsMock(imports: Import[] = []) {
  state.imports = imports;
  state.people = mockPeople();
}

/** A read export of a test team, as the server answers once it read it. */
export function mockReadImport(id: string = crypto.randomUUID()): Import {
  return {
    id,
    state: 'ready',
    createdAt: new Date().toISOString(),
    archiveSize: 4096,
    teams: [{ name: 'acme', displayName: 'Acme' }],
    bots: [{ username: 'ci', displayName: 'CI' }],
    linesDone: 0,
    linesTotal: 21,
    counts: noCounts,
    problems: [],
  };
}

function change(id: string, apply: (i: Import) => Import) {
  state.imports = state.imports.map((i) => (i.id === id ? apply(i) : i));
  mockRealtime.emit(`user:${me()}`, { type: 'import.updated' });
}

const notFound = { type: 'about:blank', title: 'Not Found', status: 404, detail: '' };

/** The server reads an upload and imports a started team at once here,
 * telling the admin as import.updated does. */
export const importHandlers = [
  http.get('/imports', ({ response }) => response(200).json({ items: state.imports })),
  http.post('/imports', ({ response }) => {
    const created: Import = { ...mockReadImport(), state: 'analyzing', linesTotal: 0 };
    state.imports = [created, ...state.imports];
    queueMicrotask(() => {
      change(created.id, () => ({ ...mockReadImport(created.id), createdAt: created.createdAt }));
    });
    return response(201).json(created);
  }),
  http.get('/imports/{importId}', ({ params, response }) => {
    const found = state.imports.find((i) => i.id === params.importId);
    if (!found) return response('default').json(notFound, { status: 404 });
    return response(200).json(found);
  }),
  http.post('/imports/{importId}/start', async ({ params, request, response }) => {
    const { team, bots = [] } = await request.json();
    const found = state.imports.find((i) => i.id === params.importId);
    if (!found) return response('default').json(notFound, { status: 404 });
    const started: Import = { ...found, state: 'importing', team, confirmedBots: bots };
    change(found.id, () => started);
    queueMicrotask(() => {
      change(found.id, (i) => ({
        ...i,
        state: 'done',
        finishedAt: new Date().toISOString(),
        linesDone: i.linesTotal,
        counts: {
          ...noCounts,
          people: 3,
          channels: 2,
          messages: 5,
          skipped: 1,
          unresolvedMentions: 1,
        },
        problems: [
          { line: 13, reason: 'malformed' },
          { line: 21, reason: 'unresolvedMention', name: 'devs' },
        ],
      }));
    });
    return response(202).json(started);
  }),
  http.get('/imports/{importId}/people', ({ query, response }) => {
    const team = query.get('team');
    const people = state.people.filter(
      (p) => team === null || p.teams.length === 0 || p.teams.includes(team),
    );
    return response(200).json(pageInOrder(people, (p) => p.username, query));
  }),
  http.put('/imports/{importId}/people', async ({ params, request, response }) => {
    const found = state.imports.find((i) => i.id === params.importId);
    if (!found) return response('default').json(notFound, { status: 404 });
    const { items } = await request.json();
    state.people = state.people.map((p) => {
      const m = items.find((x) => x.username === p.username);
      if (!m) return p;
      const next: ImportPerson = { ...p, action: m.action, suggested: false };
      if (m.accountId === undefined) delete next.accountId;
      else next.accountId = m.accountId;
      return next;
    });
    return response(204).empty();
  }),
  http.delete('/imports/{importId}', ({ params, response }) => {
    state.imports = state.imports.filter((i) => i.id !== params.importId);
    mockRealtime.emit(`user:${me()}`, { type: 'import.updated' });
    return response(204).empty();
  }),
];
