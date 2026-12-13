// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { mockRealtime } from '../../../mocks/realtime';
import { problem } from '../../../mocks/problem';

type Skill = components['schemas']['Skill'];
type SkillFile = components['schemas']['SkillFile'];
type Upload = components['schemas']['SkillFiles'];

// Skills in memory, for `pnpm dev:mock` and the tests. The caller is the
// identity mock's admin, Ada, who manages and approves every skill but
// replaces no other person's. The mock checks only what the pages show:
// SKILL.md with a name and a description, in a folder of that name. An
// archive it does not unpack: it stands for a skill named after the
// archive's first bytes.
const ada = '0193a5d0-0000-7000-8000-000000000001';
const bob = '0193a5d0-0000-7000-8000-000000000002';
const at = '2026-11-20T09:00:00Z';

interface Stored {
  skill: Skill;
  files: { path: string; content: string }[];
}

const state = { skills: [] as Stored[], next: 1 };

/** A stand-in digest: it changes with every byte, as the real one does. */
function digestOf(files: Stored['files']): string {
  let h = 0x811c9dc5;
  for (const f of files)
    for (const c of f.path + '\0' + f.content) h = Math.imul(h ^ c.charCodeAt(0), 0x01000193);
  return `sha256:${(h >>> 0).toString(16).padStart(8, '0').repeat(8)}`;
}

function stored(
  id: string,
  owner: { scope: Skill['scope']; ownerId?: string | undefined },
  files: Stored['files'],
  approved: boolean,
): Stored {
  const { scope, ownerId } = owner;
  const front = parse(files);
  const digest = digestOf(files);
  const scripts = files.some((f) => f.path.startsWith('scripts/'));
  return {
    files,
    skill: {
      id: `0193a5d0-0000-7000-8000-0000000003${id}`,
      scope,
      ...(ownerId ? { ownerId } : {}),
      name: front?.name ?? '',
      description: front?.description ?? '',
      network: 'offline',
      scripts,
      resources: { cpuMillis: 500, memoryMiB: 512, timeoutSeconds: 60 },
      digest,
      size: files.reduce((n, f) => n + f.content.length, 0),
      approved,
      ...(approved ? { approvedDigest: digest, approvedBy: ada, approvedAt: at } : {}),
      needsAdmin: scripts,
      canApprove: !approved,
      canReplace: scope !== 'person' || ownerId === ada,
      createdBy: ownerId === bob ? bob : ada,
      createdAt: at,
      updatedBy: ada,
      updatedAt: at,
    },
  };
}

const skillFile = (name: string, description: string, body: string) => ({
  path: 'SKILL.md',
  content: `---\nname: ${name}\ndescription: ${description}\n---\n${body}`,
});

/** Starts over with the organization's approved release notes and Bob's
 * stand-up summary, whose script waits for an admin. */
export function resetSkillMock() {
  state.next = 1;
  state.skills = [
    stored(
      'a1',
      { scope: 'organization' },
      [
        skillFile(
          'release-notes',
          'Writes release notes from merged changes. Use when someone asks for release notes.',
          '# Release notes\n\nGroup the changes by kind.\n',
        ),
      ],
      true,
    ),
    stored(
      'a2',
      { scope: 'person', ownerId: bob },
      [
        skillFile(
          'standup-summary',
          'Summarises the stand-up thread.',
          'Run scripts/collect.sh.\n',
        ),
        { path: 'scripts/collect.sh', content: '#!/bin/sh\n' },
      ],
      false,
    ),
  ];
}
resetSkillMock();

function parse(files: Stored['files']) {
  const text = files.find((f) => f.path === 'SKILL.md')?.content;
  const front = /^---\n([\s\S]*?)\n---\n?([\s\S]*)$/.exec(text ?? '');
  if (!front) return undefined;
  const field = (key: string) => new RegExp(`^${key}: *(.+)$`, 'm').exec(front[1] ?? '')?.[1];
  return { name: field('name'), description: field('description'), body: front[2] ?? '' };
}

type Refusal = { reason: components['schemas']['SkillProblemReason']; where?: string };

/** The files of an upload at their paths in the skill, or why not. */
function filesOf(upload: Upload): Stored['files'] | Refusal {
  if (upload.archive !== undefined)
    return [skillFile('archived-skill', 'A skill from an archive.', 'Follow the steps.\n')];
  const files: SkillFile[] = upload.files ?? [];
  if (files.length === 0) return { reason: 'empty' };
  const folder = files[0]?.path.split('/')[0] ?? '';
  const inFolder = files.every((f) => f.path.startsWith(`${folder}/`));
  const out = files.map((f) => ({
    path: inFolder ? f.path.slice(folder.length + 1) : f.path,
    content: atob(f.content),
  }));
  const front = parse(out);
  if (!out.some((f) => f.path === 'SKILL.md')) return { reason: 'noSkillFile' };
  if (!front?.name) return { reason: 'name', where: 'name' };
  if (!front.description) return { reason: 'description', where: 'description' };
  if (inFolder && folder !== front.name) return { reason: 'nameMismatch', where: folder };
  return out;
}

const refused = (r: Refusal) => ({ ...problem(422), ...r });

function details(s: Stored) {
  return {
    skill: s.skill,
    files: s.files.map((f) => ({ path: f.path, size: f.content.length })),
    body: parse(s.files)?.body ?? '',
  };
}

const find = (id: string) => state.skills.find((s) => s.skill.id === id);

/** Tells whoever manages the skill, as the server does: the admin Ada
 * (in the mock also every channel's owner), and the person. */
function changed(skill: Skill) {
  const event = { type: 'skill.updated', skillId: skill.id };
  mockRealtime.emit(`user:${ada}`, event);
  if (skill.scope === 'person' && skill.ownerId && skill.ownerId !== ada)
    mockRealtime.emit(`user:${skill.ownerId}`, event);
}

/** Another admin approves a skill: what the pages hear of only through
 * realtime. */
export function approveSkillElsewhere(name: string) {
  const s = state.skills.find((x) => x.skill.name === name);
  if (!s) return;
  s.skill = {
    ...s.skill,
    approved: true,
    approvedDigest: s.skill.digest,
    approvedBy: bob,
    canApprove: false,
  };
  changed(s.skill);
}

/** A connector's import brings a skill from its server: it waits for
 * approval like an uploaded one, and only its connector replaces it. */
export function importSkillMock(
  owner: { scope: Skill['scope']; ownerId?: string | undefined },
  connectorId: string,
  name: string,
) {
  const s = stored(
    `c${String(state.next++)}`,
    owner,
    [skillFile(name, `Imported from a connector: ${name}.`, 'Follow the steps.\n')],
    false,
  );
  s.skill = {
    ...s.skill,
    canReplace: false,
    source: { connectorId, uri: `skill://${name}/SKILL.md` },
  };
  state.skills.push(s);
  changed(s.skill);
}

export const skillHandlers = [
  http.get('/skills', ({ query, response }) => {
    const scope = query.get('scope');
    const ownerId = query.get('ownerId');
    const items = state.skills
      .map((s) => s.skill)
      .filter((s) => s.scope === scope && (ownerId === null || s.ownerId === ownerId));
    return response(200).json({ items });
  }),
  http.post('/skills', async ({ request, response }) => {
    const body = await request.json();
    const files = filesOf(body);
    if (!Array.isArray(files)) return response(422).json(refused(files));
    const ownerId = body.scope === 'person' ? ada : body.ownerId;
    const name = parse(files)?.name;
    if (
      state.skills.some(
        (s) => s.skill.scope === body.scope && s.skill.ownerId === ownerId && s.skill.name === name,
      )
    )
      return response('default').json(problem(409), { status: 409 });
    const created = stored(
      `b${String(state.next++)}`,
      { scope: body.scope, ownerId },
      files,
      false,
    );
    state.skills.push(created);
    changed(created.skill);
    return response(201).json(details(created));
  }),
  http.get('/skills/{skillId}', ({ params, response }) => {
    const s = find(params.skillId);
    if (!s) return response('default').json(problem(404), { status: 404 });
    return response(200).json(details(s));
  }),
  http.get('/skills/{skillId}/files', ({ params, query, response }) => {
    const file = find(params.skillId)?.files.find((f) => f.path === query.get('path'));
    if (!file) return response('default').json(problem(404), { status: 404 });
    return response.untyped(
      new Response(file.content, { headers: { 'Content-Type': 'application/octet-stream' } }),
    );
  }),
  http.put('/skills/{skillId}/files', async ({ params, request, response }) => {
    const s = find(params.skillId);
    if (!s) return response('default').json(problem(404), { status: 404 });
    if (!s.skill.canReplace) return response('default').json(problem(403), { status: 403 });
    const files = filesOf(await request.json());
    if (!Array.isArray(files)) return response(422).json(refused(files));
    const next = stored('', s.skill, files, false);
    if (next.skill.digest !== s.skill.digest) {
      s.files = files;
      const approvedDigest = s.skill.approvedDigest;
      s.skill = {
        ...next.skill,
        id: s.skill.id,
        ...(approvedDigest ? { approvedDigest } : {}),
        updatedAt: new Date().toISOString(),
      };
      changed(s.skill);
    }
    return response(200).json(details(s));
  }),
  http.post('/skills/{skillId}/approval', async ({ params, request, response }) => {
    const s = find(params.skillId);
    if (!s) return response('default').json(problem(404), { status: 404 });
    if ((await request.json()).digest !== s.skill.digest)
      return response('default').json(problem(409), { status: 409 });
    s.skill = {
      ...s.skill,
      approved: true,
      approvedDigest: s.skill.digest,
      approvedBy: ada,
      approvedAt: new Date().toISOString(),
      canApprove: false,
    };
    changed(s.skill);
    return response(200).json(details(s));
  }),
  http.delete('/skills/{skillId}', ({ params, response }) => {
    const s = find(params.skillId);
    if (!s) return response('default').json(problem(404), { status: 404 });
    state.skills = state.skills.filter((x) => x !== s);
    changed(s.skill);
    return response(204).empty();
  }),
];

/** Every skill in memory, for the mock of what an assistant can do. */
export const mockSkills = (): Skill[] => state.skills.map((s) => s.skill);
/** The skills' store as the proposals' mock writes through it, as the
 * server's acceptance writes through the skills service: a change
 * replaces the files and, as the admin Ada approves what she accepts,
 * approves them; a new skill is added approved. */
export const skillMock = {
  find,
  replace(id: string, files: Stored['files']) {
    const s = find(id);
    if (!s) return undefined;
    const next = stored('', s.skill, files, true);
    s.files = files;
    s.skill = { ...next.skill, id: s.skill.id, updatedAt: new Date().toISOString() };
    changed(s.skill);
    return details(s);
  },
  add(owner: { scope: Skill['scope']; ownerId?: string | undefined }, files: Stored['files']) {
    const created = stored(`b${String(state.next++)}`, owner, files, true);
    state.skills.push(created);
    changed(created.skill);
    return details(created);
  },
};
