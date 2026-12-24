// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Panel } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { Fragment, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import './waiting.css';

interface Origin {
  kind: 'message' | 'trigger' | 'toolResult' | 'file' | 'instruction';
  /** A message of the conversation; absent for any other text. */
  messageId?: string | undefined;
}

interface ForeignValue {
  value: string;
  from: readonly Origin[];
}

/**
 * Why a proposal from foreign input waits: each URL or mention, and where
 * the run read it, only as far as every reader of the channel may see it
 * (a message of the channel, by a link to it; anything else by its kind).
 * The values are shown as text, never as links: no person here wrote them.
 */
export function ForeignInput({
  values,
  title,
  intro,
  show,
}: {
  values: readonly ForeignValue[] | undefined;
  /** What it says of them, where they are no message that waits. */
  title?: string;
  intro?: string;
  /** Shows a value by its name; as it is written without it. */
  show?: (value: string) => ReactNode;
}) {
  const { t } = useTranslation();
  if (!values?.length) return null;
  return (
    <Panel title={title ?? t('inbox.foreign.title')} heading={3}>
      <p>{intro ?? t('inbox.foreign.intro')}</p>
      <ul>
        {values.map((f) => (
          <li key={f.value}>
            <code className="foreign-value">{show ? show(f.value) : f.value}</code>{' '}
            <Origins from={f.from} />
          </li>
        ))}
      </ul>
    </Panel>
  );
}

/** Where a value came from, in words; a message of the channel links to it. */
function Origins({ from }: { from: readonly Origin[] }) {
  const { t } = useTranslation();
  if (from.length === 0) return <>({t('inbox.foreign.self')})</>;
  return (
    <>
      {t('inbox.foreign.from')}{' '}
      {from.map((o, i) => (
        <Fragment key={`${o.kind}-${o.messageId ?? String(i)}`}>
          {i > 0 && ', '}
          {o.kind === 'message' && o.messageId ? (
            <Link to="/messages/$messageId" params={{ messageId: o.messageId }}>
              {t('inbox.foreign.message')}
            </Link>
          ) : (
            // A message without an id is of another channel (docs/explanation/documents-and-polls.md).
            t(o.kind === 'message' ? 'inbox.foreign.messageElsewhere' : `inbox.foreign.${o.kind}`)
          )}
        </Fragment>
      ))}
    </>
  );
}
