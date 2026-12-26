// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Fact, FactList } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { usePersonLookup } from '../../people/directory';
import type { PreviewPart } from '../queries';

/**
 * The channel applying creates: whether it is public or private, its
 * topic, labels and members, and each guest, with who invites them:
 * applying itself for an admin, else an admin afterwards.
 */
export function ChannelPart({ channel: c }: { channel: NonNullable<PreviewPart['channel']> }) {
  const { t } = useTranslation();
  const person = usePersonLookup();
  const people = c.members.map((id) => person(id)?.displayName ?? t('templates.applied.someone'));
  return (
    <>
      <p>
        {t(
          c.kind === 'public'
            ? 'templates.preview.publicChannel'
            : 'templates.preview.privateChannel',
        )}
      </p>
      <FactList layout="rows">
        {c.topic && <Fact label={t('templates.preview.topic')}>{c.topic}</Fact>}
        {c.labels.length > 0 && (
          <Fact label={t('templates.preview.labels')}>{c.labels.join(', ')}</Fact>
        )}
        {people.length > 0 && (
          <Fact label={t('templates.preview.members')}>{people.join(', ')}</Fact>
        )}
        {c.guests.length > 0 && (
          <Fact label={t('templates.preview.guests')}>
            <span className="template-text">{c.guests.join('\n')}</span>
          </Fact>
        )}
      </FactList>
      {c.guests.length > 0 && (
        <p>{t(c.invites ? 'templates.preview.invites' : 'templates.preview.adminInvites')}</p>
      )}
    </>
  );
}
