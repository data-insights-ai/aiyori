// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { TabPanel, Tabs } from '@data-insights-ai/ui';
import { type ReactNode, useState } from 'react';
import { useTranslation } from 'react-i18next';

/** Whose records a scope holds: the reader's own, the organization's, an
 * assistant's or other people's; on the connectors the organization's
 * catalog of servers comes first. A channel's are on its Agents tab. */
export type Scope = 'catalog' | 'mine' | 'organization' | 'assistant' | 'people';

/**
 * Whose records an AI section shows, the same way and in the same words
 * on every one: yours or the organization's first, then an assistant's or
 * the people's. One collection at a time, under its own
 * toolbar.
 */
export function ScopeTabs<S extends Scope>({
  scopes,
  children,
}: {
  scopes: readonly [S, ...S[]];
  /** The collection of the chosen scope. */
  children: (scope: S) => ReactNode;
}) {
  const { t } = useTranslation();
  const [scope, setScope] = useState<S>(scopes[0]);
  const labels: Record<Scope, string> = {
    catalog: t('connectors.catalog'),
    mine: t('sections.scope.mine'),
    organization: t('sections.scope.organization'),
    assistant: t('sections.scope.assistants'),
    people: t('sections.scope.people'),
  };
  return (
    <div>
      <Tabs
        label={t('sections.scope.label')}
        value={scope}
        onChange={(value) => {
          setScope(value as S);
        }}
        items={scopes.map((s) => ({ value: s, label: labels[s] }))}
      />
      <TabPanel value={scope}>{children(scope)}</TabPanel>
    </div>
  );
}
