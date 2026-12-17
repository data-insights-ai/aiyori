// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Badge, Entry, EntryDetail, EntryEnd, EntryList, Panel } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { entryOf } from '../../../i18n/i18n';
import { usePersonLookup } from '../../people/directory';

const runtimes = {
  hosted: 'invocations.runtime.hosted',
  external: 'invocations.runtime.external',
  none: 'invocations.runtime.none',
} as const;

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
    return p && p.kind !== 'person' ? [p] : [];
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
                  {a.runtime ? t(entryOf(runtimes, a.runtime) ?? a.runtime) : t(runtimes.none)}
                </Badge>
              </EntryEnd>
            </Entry>
          ))}
        </EntryList>
      )}
    </Panel>
  );
}
