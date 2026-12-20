// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { mockRealtime } from '../../../mocks/realtime';
import { addProposalSource, type Decided } from '../../notify/mocks/proposals';
import { mockReleaseHelper } from './assistants';
import { skillMock } from './skills';

type Proposal = components['schemas']['SkillProposal'];
type SkillFile = components['schemas']['SkillFile'];

// Skill proposals in memory, for `pnpm dev:mock` and the tests: the
// caller, the admin Ada, decides every one. Files are kept as text; the
// contract carries them in base64.
const ada = '0193a5d0-0000-7000-8000-000000000001';
const releaseNotes = '0193a5d0-0000-7000-8000-0000000003a1';

interface Stored {
  proposal: Proposal;
  files: { path: string; content: string }[];
}

const state = { proposals: [] as Stored[] };

/** UTF-8 text in base64, as the contract carries bytes. */
const b64 = (text: string) => btoa(String.fromCharCode(...new TextEncoder().encode(text)));
const text = (base64: string) =>
  new TextDecoder().decode(Uint8Array.from(atob(base64), (c) => c.charCodeAt(0)));

function proposal(
  id: string,
  fields: Omit<Proposal, 'id' | 'digest' | 'size' | 'assistantId' | 'createdAt'>,
  files: Stored['files'],
): Stored {
  return {
    files,
    proposal: {
      id: `0193a5d0-0000-7000-8000-0000000004${id}`,
      digest: `sha256:${id.padEnd(64, '0')}`,
      size: files.reduce((n, f) => n + f.content.length, 0),
      assistantId: mockReleaseHelper()?.id ?? '',
      createdAt: '2026-12-03T16:20:00Z',
      ...fields,
    },
  };
}

/** Starts over with a change to the organization's release notes, whose
 * reason hides a direction override, and a new skill for Ada. */
export function resetSkillProposalMock() {
  state.proposals = [
    proposal(
      'a1',
      {
        skillId: releaseNotes,
        scope: 'organization',
        name: 'release-notes',
        reason: 'Ada asked twice for the version number; the notes never named it.‮',
        requestedBy: ada,
      },
      [
        {
          path: 'SKILL.md',
          content:
            '---\nname: release-notes\ndescription: Writes release notes from merged changes. Use when someone asks for release notes.\n---\n# Release notes\n\nName the version first.\nGroup the changes by kind.\n',
        },
        {
          path: 'references/example.md',
          content: '# 1.4.0\n\n## Fixes\n- Search finds threads again.\n',
        },
      ],
    ),
    proposal(
      'a2',
      {
        scope: 'person',
        ownerId: ada,
        name: 'meeting-notes',
        reason: 'Ada asks for meeting notes every Monday in the same shape.',
        requestedBy: ada,
      },
      [
        {
          path: 'SKILL.md',
          content:
            "---\nname: meeting-notes\ndescription: Writes meeting notes with decisions and owners. Use for a meeting's thread.\n---\n1. List the decisions.\n2. List each action item with its owner and date.\n",
        },
      ],
    ),
  ];
}
resetSkillProposalMock();

const find = (id: string) => state.proposals.find((p) => p.proposal.id === id);

/** Tells Ada, as the server tells the people a proposal reached. */
function told(id: string) {
  mockRealtime.emit(`user:${ada}`, { type: 'proposals.changed', proposalId: id });
}

/** An assistant proposes while the page is open: it hears of it only
 * through realtime. For an agent's skill, the release helper owns it. */
export function proposeSkillElsewhere(name: string, scope: 'person' | 'agent' = 'person') {
  const p = proposal(
    `c${String(state.proposals.length)}`,
    {
      scope,
      ownerId: scope === 'agent' ? (mockReleaseHelper()?.id ?? '') : ada,
      name,
      reason: 'Proposed while the page was open.',
      requestedBy: ada,
    },
    [
      {
        path: 'SKILL.md',
        content: `---\nname: ${name}\ndescription: A skill proposed later.\n---\nFollow the steps.\n`,
      },
    ],
  );
  state.proposals.unshift(p);
  told(p.proposal.id);
}

/** A proposal with every file on both sides, as getProposal gives it. */
function compared(p: Stored) {
  const current = p.proposal.skillId ? (skillMock.find(p.proposal.skillId)?.files ?? []) : [];
  const paths = [...new Set([...p.files, ...current].map((f) => f.path))].sort();
  return {
    proposal: p.proposal,
    ...(p.proposal.skillId
      ? { skillDigest: skillMock.find(p.proposal.skillId)?.skill.digest ?? '' }
      : {}),
    files: paths.map((path) => {
      const proposed = p.files.find((f) => f.path === path);
      const now = current.find((f) => f.path === path);
      return {
        path,
        ...(proposed ? { proposed: b64(proposed.content) } : {}),
        ...(now ? { current: b64(now.content) } : {}),
      };
    }),
  };
}

function accept(p: Stored, body: { skillDigest?: string; files?: SkillFile[] }): Decided {
  const files = body.files?.map((f) => ({ path: f.path, content: text(f.content) })) ?? p.files;
  const id = p.proposal.skillId;
  if (id && body.skillDigest !== skillMock.find(id)?.skill.digest) return { status: 409 };
  const written = id ? skillMock.replace(id, files) : skillMock.add(p.proposal, files);
  if (!written) return { status: 404 };
  state.proposals = state.proposals.filter((x) => x !== p);
  told(p.proposal.id);
  return { details: written as unknown as Record<string, unknown> };
}

const waiting = (p: Proposal, details: object) => ({
  id: p.id,
  kind: 'skill',
  proposedBy: p.assistantId,
  createdAt: p.createdAt,
  decidable: true,
  details: details as Record<string, unknown>,
});

// The skill proposals that wait for Ada, among her proposals.
addProposalSource({
  kinds: ['skill'],
  list: () => state.proposals.map((p) => waiting(p.proposal, p.proposal)),
  one: (id) => {
    const p = find(id);
    return p ? waiting(p.proposal, compared(p)) : undefined;
  },
  accept: (w, edits) => {
    const p = find(w.id);
    return p ? accept(p, edits ?? {}) : { status: 404 };
  },
  reject: (w) => {
    const p = find(w.id);
    if (!p) return { status: 404 };
    state.proposals = state.proposals.filter((x) => x !== p);
    told(p.proposal.id);
    return undefined;
  },
});
