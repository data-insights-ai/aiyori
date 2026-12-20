// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Panel, TextLink } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

const settingsPages = [
  { label: 'sections.skills', to: '/settings/ai/skills' },
  { label: 'sections.skillProposals', to: '/settings/ai/skill-proposals' },
  { label: 'sections.aiHooks', to: '/settings/ai/rules' },
  { label: 'sections.aiBilling', to: '/settings/ai/keys' },
  { label: 'sections.connectors', to: '/settings/connectors' },
] as const;

const adminPages = [
  { label: 'sections.instructions', to: '/admin/ai/instructions' },
  { label: 'sections.skills', to: '/admin/ai/skills' },
  { label: 'sections.aiHooks', to: '/admin/ai/rules' },
  { label: 'sections.aiBilling', to: '/admin/ai/keys' },
  { label: 'sections.connectors', to: '/admin/ai/connectors' },
] as const;

/**
 * What only an agent that runs in Aiyori has (docs/explanation/agents.md, "Inside and
 * outside differ"): its skills, the proposals of skills, rules,
 * keys, connectors and, for admins, the organization's instructions.
 * They keep their own pages; the section links there, the settings' for
 * a person, the administration's for an admin on Administration → Agents.
 */
export function HostedSection({ admin }: { admin: boolean }) {
  const { t } = useTranslation();
  return (
    <Panel title={t('assistants.hosted.title')} heading={3}>
      <p className="hint">{t('assistants.hosted.intro')}</p>
      <ul className="assistant-hosted">
        {(admin ? adminPages : settingsPages).map((p) => (
          <li key={p.to}>
            <TextLink render={<Link to={p.to} />}>{t(p.label)}</TextLink>
          </li>
        ))}
      </ul>
    </Panel>
  );
}
