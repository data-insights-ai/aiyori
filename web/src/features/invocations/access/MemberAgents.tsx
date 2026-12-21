// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Badge, Entry, EntryDetail, EntryEnd, EntryList, Panel } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { usePersonLookup } from '../../people/directory';

/**
 * The agents that are members of a conversation (ADR 0040): they answer
 * and read here as members, every call logged; each named by where its
 * work runs, as its badge in the messages says.
 */
export function MemberAgents({ members }: { members: ReadonlySet<string> }) {
  const { t } = useTranslation();
  const personOf = usePersonLookup();
  const agents = [...members].flatMap((id) => {
    const p = personOf(id);
    return p && p.kind === 'agent' ? [p] : [];
  });
  const title = t('invocations.access.membersTitle');
  return (
    <Panel title={title} heading={3}>
      {agents.length === 0 ? (
        <p className="hint">{t('invocations.access.noMembers')}</p>
      ) : (
        <EntryList label={title}>
          {agents.map((a) => (
            <Entry key={a.id}>
              {a.displayName}
              <EntryDetail>{t('invocations.access.memberLogged')}</EntryDetail>
              <EntryEnd>
                <Badge tone={a.runtime === 'hosted' ? 'inferred' : 'quiet'} track="prose">
                  {t(
                    a.runtime === 'external'
                      ? 'invocations.runtime.external'
                      : 'invocations.runtime.hosted',
                  )}
                </Badge>
              </EntryEnd>
            </Entry>
          ))}
        </EntryList>
      )}
    </Panel>
  );
}
