// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Panel } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { Fragment } from 'react';
import { useTranslation } from 'react-i18next';

import { useNames } from '../people/directory';
import './record.css';
import type { ChannelEntry } from './queries';

type Origin = NonNullable<ChannelEntry['foreignInput']>[number]['from'][number];

/** Who wrote an entry, when automation did (docs/explanation/documents-and-polls.md): "by assistant
 * Ann's helper", "for Ann, by Workflow: Standup" (a workflow's account is
 * named after it), "by a poll" (a closed poll's decision, linked to the
 * poll); undefined for a person's entry. */
export function useBy() {
  const { t } = useTranslation();
  const name = useNames();
  return (e: ChannelEntry): string | undefined => {
    const kind = e.by?.kind;
    if (kind === 'poll') return t('memory.by.poll');
    if (kind !== 'assistant' && kind !== 'workflow') return undefined;
    if (!e.proposedBy) return t(`memory.by.${kind}Gone`);
    const values = { name: name(e.proposedBy), person: e.requestedBy ? name(e.requestedBy) : '' };
    return t(e.requestedBy ? `memory.by.${kind}For` : `memory.by.${kind}`, values);
  };
}

/**
 * Why a proposal from foreign input waits: each URL or mention, and where
 * the run read it, only as far as every reader of the channel may see it
 * (a message of the channel, by a link to it; anything else by its kind).
 * The values are shown as text, never as links: no person here wrote them.
 */
export function ForeignInput({ entry }: { entry: ChannelEntry }) {
  const { t } = useTranslation();
  if (!entry.foreignInput?.length) return null;
  return (
    <Panel title={t('memory.foreign.title')} heading={3}>
      <p>{t('memory.foreign.intro')}</p>
      <ul>
        {entry.foreignInput.map((f) => (
          <li key={f.value}>
            <code className="foreign-value">{f.value}</code> <Origins from={f.from} />
          </li>
        ))}
      </ul>
    </Panel>
  );
}

/** Where a value came from, in words; a message of the channel links to it. */
function Origins({ from }: { from: readonly Origin[] }) {
  const { t } = useTranslation();
  if (from.length === 0) return <>({t('memory.foreign.self')})</>;
  return (
    <>
      {t('memory.foreign.from')}{' '}
      {from.map((o, i) => (
        <Fragment key={`${o.kind}-${o.id ?? String(i)}`}>
          {i > 0 && ', '}
          {o.kind === 'message' && o.id ? (
            <Link to="/messages/$messageId" params={{ messageId: o.id }}>
              {t('memory.foreign.message')}
            </Link>
          ) : (
            // A message without an id is of another channel (docs/explanation/documents-and-polls.md).
            t(o.kind === 'message' ? 'memory.foreign.messageElsewhere' : `memory.foreign.${o.kind}`)
          )}
        </Fragment>
      ))}
    </>
  );
}
