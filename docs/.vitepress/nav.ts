// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The site's navigation, in English: a section per audience, and the
// generated API and MCP reference (internal/apidocs, and
// the mcp module's internal/httpapi/mcpdocs, the binary's role mcp-docs).
// check.ts fails on a page no sidebar reaches (pagesMissingFrom).
import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import type { DefaultTheme } from 'vitepress';

type Item = DefaultTheme.SidebarItem;

/** The sidebar of the API reference, written with its pages: its index,
 * a page per tag and the schemas. The MCP tools are one page, which the
 * pages for developers link. */
export function apiSidebar(docs: string): Item[] {
  return JSON.parse(readFileSync(join(docs, '.vitepress/generated/api.json'), 'utf8')) as Item[];
}

/** The pages of the handbook, in the sidebar's order, under /how-to/use/
 * and /how-to/administer/. */
const usePages = ['get-started', 'write', 'later', 'search', 'notifications', 'assistants', 'agents', 'workflows', 'own-google-app', 'settings-and-privacy', 'problems'] as const;
const administerPages = ['set-up', 'people', 'sign-on', 'provisioning', 'rules', 'integrations', 'scan-attachments', 'google-workspace', 'data', 'legal-holds', 'ai', 'agents', 'workflows'] as const;

type Titles = Record<(typeof usePages)[number] | (typeof administerPages)[number], string>;

/** The handbook's sidebar: its people's and admins' pages. */
function handbook(): Item[] {
  return [
    { text: 'People', items: usePages.map((p) => ({ text: titles[p], link: `/how-to/use/${p}` })) },
    { text: 'Admins', items: administerPages.map((p) => ({ text: titles[p], link: `/how-to/administer/${p}` })) },
  ];
}

const titles: Titles = {
  'get-started': 'Get started',
  write: 'Write and organize',
  later: 'Drafts, scheduled messages and reminders',
  search: 'Search',
  notifications: 'Notifications',
  assistants: 'Assistants',
  agents: 'Agents',
  workflows: 'Workflows',
  'own-google-app': 'Your own Google app',
  'settings-and-privacy': 'Profile, settings and privacy',
  problems: 'Problems and questions',
  'set-up': 'Set up a workspace',
  people: 'People and accounts',
  'sign-on': 'Single sign-on',
  provisioning: 'Provisioning (SCIM)',
  rules: 'Workspace rules',
  integrations: 'Integrations',
  'scan-attachments': 'Scan attachments for malware',
  'google-workspace': 'Google Workspace',
  data: 'Data',
  'legal-holds': 'Legal holds',
  ai: 'AI',
};

const adrs: [string, string][] = [
  ['0001-structure', '0001 Structure'],
  ['0002-frontend-separate-from-the-api', '0002 Front end separate from the API'],
  ['0003-api-contract', '0003 API contract'],
  ['0004-internal-mtls', '0004 Internal mutual TLS'],
  ['0005-assistants-and-billing', '0005 Assistants and billing'],
  ['0006-end-to-end-encryption', '0006 End-to-end encryption'],
  ['0007-redis-and-postgres', '0007 Redis and PostgreSQL'],
  ['0008-passkeys-and-server-side-sessions', '0008 Passkeys and server-side sessions'],
  ['0009-api-keys-and-scopes', '0009 API keys and scopes'],
  ['0010-agent-capabilities', '0010 Agent capabilities'],
  ['0011-audit-log', '0011 Audit log'],
  ['0012-notifications', '0012 Notifications'],
  ['0013-egress', '0013 Egress'],
  ['0014-user-groups', '0014 User groups'],
  ['0015-single-sign-on', '0015 Single sign-on'],
  ['0016-retention-and-personal-data', '0016 Retention and personal data'],
  ['0017-shared-channels-and-link-previews', '0017 Shared channels and link previews'],
  ['0018-feature-modules', '0018 Feature modules'],
  ['0019-guests', '0019 Guests'],
  ['0020-provisioning', '0020 Provisioning over SCIM'],
  ['0021-kubernetes', '0021 Kubernetes'],
  ['0023-legal-hold-and-ediscovery', '0023 Legal hold and eDiscovery'],
  ['0024-system-messages', '0024 System messages'],
  ['0025-licensing', '0025 Licensing'],
  ['0028-release-trust', '0028 Release trust'],
  ['0029-person-first-connectors', '0029 Person-first connectors'],
  ['0030-assistant-workspace', '0030 Assistant workspace'],
  ['0031-always-allow', '0031 Always allow'],
  ['0032-realtime-and-sync', '0032 Realtime and sync'],
  ['0033-api-compatibility-and-versions', '0033 API compatibility and versions'],
  ['0034-many-instances-on-one-platform', '0034 Many instances on one platform'],
  ['0035-oauth-for-mcp-clients', '0035 OAuth for MCP clients'],
  ['0036-encrypted-backups-carry-their-secrets', '0036 Encrypted backups carry their secrets'],
  ['0037-workflows', '0037 Workflows across channels'],
  ['0038-channel-document-and-polls', '0038 Documents, the channel document and polls'],
  ['0039-assistant-templates', '0039 Assistant templates'],
  ['0040-one-participant-model-for-agents', '0040 One participant model for agents'],
];

/** The English sidebar of the pages for operators, agent developers and
 * contributors. */
function develop(): Item[] {
  return [
    {
      text: 'Evaluate and audit',
      items: [
        { text: 'Product', link: '/explanation/product' },
        { text: 'Changelog', link: '/reference/changelog' },
        { text: 'Security', link: '/explanation/security' },
        { text: 'Threat model', link: '/explanation/threat-model' },
        { text: 'End-to-end encryption', link: '/explanation/encryption' },
        { text: 'AI assistants for admins', link: '/explanation/assistants-for-admins' },
      ],
    },
    {
      text: 'Operate',
      items: [
        { text: 'Install Aiyori on a server', link: '/tutorials/install-on-a-server' },
        { text: 'Run Aiyori locally', link: '/tutorials/run-locally' },
        { text: 'Operate a Compose host or a cluster', link: '/how-to/operate-a-compose-host' },
        { text: 'Run a load test', link: '/how-to/run-a-load-test' },
        { text: 'Configuration', link: '/reference/configuration' },
        { text: 'Mattermost import format', link: '/reference/mattermost-import' },
        { text: 'Postmortem template', link: '/reference/postmortem-template' },
      ],
    },
    {
      text: 'Build on the API',
      items: [
        { text: 'Build an agent', link: '/how-to/build-an-agent' },
        { text: 'Connect a Grok Bot', link: '/how-to/connect-a-grok-bot' },
        { text: 'API reference', link: '/reference/api/' },
        { text: 'Problem types', link: '/reference/problems' },
        { text: 'MCP tools', link: '/reference/mcp/' },
      ],
    },
    {
      text: 'Contribute',
      items: [
        { text: 'Architecture', link: '/explanation/architecture' },
        { text: 'Code tour', link: '/explanation/code-tour' },
        { text: 'How assistants are built', link: '/explanation/assistants' },
        { text: 'Web app', link: '/explanation/frontend' },
        { text: 'Testing', link: '/explanation/testing' },
        { text: 'Folder structure', link: '/reference/folder-structure' },
        { text: 'Glossary', link: '/reference/glossary' },
        {
          text: 'Decisions',
          link: '/adr/',
          collapsed: true,
          items: adrs.map(([file, text]) => ({ text, link: `/adr/${file}` })),
        },
      ],
    },
  ];
}

/** The sidebars: the handbook, and the pages for developers. */
export function sidebars(): Record<'handbook' | 'develop', Item[]> {
  return {
    handbook: handbook(),
    develop: develop(),
  };
}

/** The route of a page file relative to docs/, as a sidebar links it. */
function route(file: string): string {
  const page = file.replace(/\.md$/, '').replace(/(^|\/)(README|index)$/, '$1');
  return `/${page}`;
}

function links(items: Item[]): string[] {
  return items.flatMap((i) => [...(i.link ? [i.link] : []), ...links(i.items ?? [])]);
}

/** The page files under docs/, relative to it. */
export function pages(docs: string): string[] {
  return readdirSync(docs, { recursive: true, encoding: 'utf8' })
    .filter((f) => f.endsWith('.md') && !f.split('/').some((part) => part.startsWith('.') || part === 'node_modules'))
    .sort();
}

/**
 * The pages no sidebar links, the start page aside (the site's title
 * links it).
 */
export function pagesMissingFrom(docs: string, sidebars: Item[][]): string[] {
  const linked = new Set(sidebars.flatMap(links));
  return pages(docs).filter((f) => route(f) !== '/' && !linked.has(route(f)));
}
