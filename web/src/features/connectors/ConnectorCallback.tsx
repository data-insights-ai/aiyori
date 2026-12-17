// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Notice, NoticeTitle, toast } from '@data-insights-ai/ui';
import { Link, useRouter } from '@tanstack/react-router';
import { useEffect } from 'react';
import { useTranslation } from 'react-i18next';

import { SignInCallbackPage, signInAnswer, useFinishOnce } from '../../app/signInCallback';
import { ConnectorError } from './ConnectorError';
import {
  type ConnectorConnection as Connection,
  useConnectorServers,
  useFinishConnectorSignIn,
} from './connectorQueries';

/** /connectors/callback: where an authorization server sends the browser
 * back. It finishes the sign-in once, from this session, and says how it
 * went; a sign-in that named the page it came from (Settings → Connectors,
 * a call waiting for Google) goes back there with a toast. */
export function ConnectorCallbackPage() {
  const { t } = useTranslation();
  const router = useRouter();
  const { mutateAsync } = useFinishConnectorSignIn();
  const servers = useConnectorServers().data ?? [];
  // The authorization server sends the code or an error, and its issuer.
  const finished = useFinishOnce(() => signInAnswer(['code', 'iss', 'error']), mutateAsync);
  const done = finished.status === 'done' ? finished.data : undefined;
  const server = servers.find((s) => s.id === done?.connection.serverId)?.title ?? '';
  const account = done?.connection.account ?? '';
  const connected = account
    ? t('connectors.connectedAs', { name: server, account })
    : t('connectors.connectedTo', { name: server });
  const returnTo = done?.returnTo;
  useEffect(() => {
    if (!returnTo || !server) return;
    toast({ title: connected });
    router.history.replace(returnTo);
  }, [returnTo, server, connected, router]);
  return (
    <SignInCallbackPage
      title={t('connectors.callback')}
      finishing={t('connectors.finishing')}
      pending={finished.status === 'pending'}
    >
      {finished.status === 'nothing' && (
        <Notice tone="neutral" variant="line">
          <NoticeTitle>{t('connectors.nothingToFinish')}</NoticeTitle>
        </Notice>
      )}
      {finished.status === 'failed' && <ConnectorError error={finished.error} />}
      {done && (
        <div role="status">
          <Notice tone="ok" variant="line">
            <NoticeTitle>{connected}</NoticeTitle>
          </Notice>
        </div>
      )}
      {finished.status !== 'pending' && <BackLink connection={done?.connection} />}
    </SignInCallbackPage>
  );
}

/** Back to where the connection is listed: the organization's under
 * Administration → AI, a channel's on its Agents tab, one's own under
 * Settings → Connectors. */
function BackLink({ connection }: { connection: Connection | undefined }) {
  const { t } = useTranslation();
  const label = t('connectors.back');
  if (connection?.side === 'organization') return <Link to="/admin/ai/connectors">{label}</Link>;
  if (connection?.side === 'channel' && connection.ownerId)
    return (
      <Link
        to="/channels/$channelId/details/$tab"
        params={{ channelId: connection.ownerId, tab: 'agents' }}
      >
        {label}
      </Link>
    );
  return <Link to="/settings/connectors">{label}</Link>;
}
