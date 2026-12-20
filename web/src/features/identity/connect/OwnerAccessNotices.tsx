// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { ErrorText } from '../../../ui/ErrorText';
import { ToolNotice } from '../../../ui/page/toolNotice';
import { useChannelLabel } from '../../chat/channels';
import { useMe } from '..';
import { useScopeWords } from '../keys';
import './connect.css';
import { type OwnerDecision, useDecideOwnerAccess, useOwnerAccessRequests } from './queries';

type Request = components['schemas']['OwnerAccessRequest'];

/** A connected tool's requests to read with the person's memberships
 * (docs/explanation/mcp-oauth.md), at the top of every page until decided: for this request
 * (an hour, or until it answers the person's message it names), until
 * the connection ends, or not at all. The tool's reason is its own text
 * and is shown as such. */
export function OwnerAccessNotices() {
  const requests = useOwnerAccessRequests().data ?? [];
  return requests.map((r) => <OwnerAccessNotice key={r.id} request={r} />);
}

function OwnerAccessNotice({ request: r }: { request: Request }) {
  const { t } = useTranslation();
  const me = useMe();
  const channel = useChannelLabel(me.data?.id ?? '');
  const words = useScopeWords();
  const decide = useDecideOwnerAccess();
  const title = t('identity.ownerAccess.title', {
    name: r.client.name,
    host: r.client.provenHost,
  });
  const answer = (decision: OwnerDecision) => {
    decide.mutate({ id: r.id, decision });
  };
  return (
    <ToolNotice
      title={title}
      actions={
        <>
          <Button
            variant="secondary"
            disabled={decide.isPending}
            onClick={() => {
              answer('request');
            }}
          >
            {t('identity.ownerAccess.request')}
          </Button>
          <Button
            variant="secondary"
            disabled={decide.isPending}
            onClick={() => {
              answer('standing');
            }}
          >
            {t('identity.ownerAccess.standing')}
          </Button>
          <Button
            variant="ghost"
            disabled={decide.isPending}
            onClick={() => {
              answer('refused');
            }}
          >
            {t('identity.ownerAccess.refuse')}
          </Button>
        </>
      }
    >
      <p>{t('identity.ownerAccess.reason', { reason: r.reason })}</p>
      {r.channelId && (
        <p className="connect-note">
          {t('identity.ownerAccess.answering', { channel: channel(r.channelId) })}
        </p>
      )}
      <p className="connect-note">
        {t('identity.ownerAccess.what', {
          scopes: r.scopes.map(words.scope).join(', '),
          where: r.channels ? r.channels.map(channel).join(', ') : t('identity.keys.everyChannel'),
        })}
      </p>
      <ErrorText error={decide.error} />
    </ToolNotice>
  );
}
