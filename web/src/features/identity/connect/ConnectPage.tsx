// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Badge,
  Button,
  Loading,
  Notice,
  NoticeBody,
  NoticeText,
  NoticeTitle,
  Page,
  PageHeader,
  PageHeaderTitle,
  Stack,
} from '@data-insights-ai/ui';
import { useParams } from '@tanstack/react-router';
import { useEffect, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { usePageTitle } from '../../../app/pageTitle';
import { ErrorText } from '../../../ui/ErrorText';
import { leaveFor } from '../../../ui/navigation/leave';
import { endOfDay } from '../../../ui/when';
import { useTimeZone } from '../../people';
import { forgetAfterSignIn } from '../signin';
import './connect.css';
import {
  AccountField,
  type Draft,
  LimitFields,
  newAccount,
  ScopesField,
  useOffered,
  useShown,
} from './ConsentFields';
import {
  type OAuthApproval,
  useApproveRequest,
  useOAuthRequest,
  useRefuseRequest,
} from './queries';

export { ConnectStartPage } from './StartPage';

type OAuthRequest = components['schemas']['OAuthRequest'];

/** /connect/:requestId: an MCP client asks to act as one of the person's
 * own service accounts (docs/explanation/mcp-oauth.md). The page names the client with the
 * host the server proved (anyone can register any name), lets the person
 * pick or create the account, untick scopes, limit channels and set an
 * end, and sends the browser back to the client either way. */
export function ConnectPage() {
  const { t } = useTranslation();
  // Not strict: the page reads its parameter in any frame it is mounted in.
  const { requestId = '' } = useParams({ strict: false });
  useEffect(forgetAfterSignIn, []);
  const request = useOAuthRequest(requestId);
  usePageTitle(t('identity.connect.title'));
  return (
    <Page width="form">
      <PageHeader>
        <PageHeaderTitle>{t('identity.connect.title')}</PageHeaderTitle>
      </PageHeader>
      <p className="connect-note">{t('identity.connect.intro')}</p>
      {request.isPending && <Loading label={t('ui.loading')} />}
      {request.isError && (
        <Notice tone="danger">
          <NoticeText>
            <NoticeTitle>{t('identity.connect.gone')}</NoticeTitle>
            <NoticeBody>{t('identity.connect.goneBody')}</NoticeBody>
          </NoticeText>
        </Notice>
      )}
      {request.data && <Consent request={request.data} />}
    </Page>
  );
}

/** Where the browser goes back to: for a confirmed client the host the
 * server proved; otherwise the redirect URI's own host (or private-use
 * scheme), since a client with a metadata document is proven at the
 * document's host but may return elsewhere, such as to the device. */
function returnsTo(request: OAuthRequest): string {
  if (request.client.confirmed) return request.client.provenHost;
  try {
    const url = new URL(request.redirectUri);
    return url.host || url.protocol.slice(0, -1);
  } catch {
    return request.redirectUri;
  }
}

function Consent({ request }: { request: OAuthRequest }) {
  const { t } = useTranslation();
  const refuse = useRefuseRequest(request.id);
  const c = request.client;
  return (
    <Stack gap={24}>
      <section className="connect-client" aria-label={t('identity.connect.client')}>
        <p className="connect-client-name">{c.name}</p>
        <p>
          {t('identity.connect.returnsTo')} <strong>{returnsTo(request)}</strong>{' '}
          {!c.confirmed && <Badge tone="warn">{t('identity.connect.unconfirmed')}</Badge>}
        </p>
        {!c.confirmed && (
          <p className="connect-note">
            {t(
              `identity.connect.unconfirmedBody.${c.source === 'dynamic' ? 'dynamic' : 'metadata'}`,
            )}
          </p>
        )}
      </section>
      {request.mayConsent ? (
        <Approval request={request} />
      ) : (
        <Notice tone="neutral">
          <NoticeText>
            <NoticeTitle>{t('identity.connect.mayNot')}</NoticeTitle>
          </NoticeText>
        </Notice>
      )}
      <div>
        <Button
          variant="secondary"
          loading={refuse.isPending}
          onClick={() => {
            refuse.mutate(undefined, {
              onSuccess: (to) => {
                leaveFor(to);
              },
            });
          }}
        >
          {t('identity.connect.refuse')}
        </Button>
        <ErrorText error={refuse.error} />
      </div>
    </Stack>
  );
}

/** The approval of d; a step-up (widening the account's grant) sends
 * the message's yes as shown and none of the limits the grant keeps; a
 * new account takes no channel limit. */
function approvalOf(
  d: Draft,
  scopes: string[],
  expiresAt: string | undefined,
  widening: boolean,
): OAuthApproval {
  const account =
    d.account === newAccount
      ? { newServiceAccount: d.name.trim() }
      : { serviceAccountId: d.account };
  if (widening) return { scopes, ...account, messageIsYes: d.messageIsYes };
  return {
    scopes,
    ...account,
    ...(d.channels.length > 0 && d.account !== newAccount ? { channels: d.channels } : {}),
    ...(expiresAt ? { expiresAt } : {}),
    ...(d.messageIsYes ? { messageIsYes: true } : {}),
  };
}

function Approval({ request }: { request: OAuthRequest }) {
  const { t } = useTranslation();
  const id = useId();
  const zone = useTimeZone();
  const offered = useOffered(request);
  const approve = useApproveRequest(request.id);
  // A step-up (the tool asks for more) widens the grant there is, which
  // keeps its channels, end and the message's yes unless changed here.
  const grantOn = (account: string) => request.granted?.find((g) => g.serviceAccountId === account);
  const [draft, setDraft] = useState<Draft>(() => ({
    account: request.granted?.[0]?.serviceAccountId ?? newAccount,
    name: request.client.name.slice(0, 100),
    unticked: [],
    channels: [],
    expires: '',
    messageIsYes: request.granted?.[0]?.messageIsYes ?? false,
  }));
  const widening = grantOn(draft.account) !== undefined;
  const change = (next: Partial<Draft>) => {
    setDraft((d) => ({ ...d, ...next }));
  };
  // Only what the page shows goes out: nothing while the scopes load.
  const shown = useShown(offered);
  const chosen = shown.filter((s) => !draft.unticked.includes(s));
  return (
    <form
      className="connect-form"
      onSubmit={(event) => {
        event.preventDefault();
        const expiresAt = endOfDay(draft.expires, zone)?.toISOString();
        approve.mutate(approvalOf(draft, chosen, expiresAt, widening), {
          onSuccess: (to) => {
            leaveFor(to);
          },
        });
      }}
    >
      <Stack variant="form">
        <AccountField
          id={id}
          account={draft.account}
          name={draft.name}
          onAccount={(account) => {
            change({ account, messageIsYes: grantOn(account)?.messageIsYes ?? false });
          }}
          onName={(name) => {
            change({ name });
          }}
        />
        <ScopesField
          request={request}
          held={grantOn(draft.account)?.scopes ?? []}
          offered={offered}
          chosen={chosen}
          onChange={(next) => {
            change({ unticked: offered.filter((s) => !next.includes(s)) });
          }}
        />
        <LimitFields
          id={id}
          draft={draft}
          limits={widening ? 'kept' : draft.account === newAccount ? 'new' : 'chosen'}
          ownerReading={request.ownerReading}
          change={change}
        />
        <p className="connect-note">{t('identity.connect.acts')}</p>
        <div>
          <Button type="submit" loading={approve.isPending} disabled={chosen.length === 0}>
            {t('identity.connect.approve')}
          </Button>
        </div>
        <ErrorText error={approve.error} />
      </Stack>
    </form>
  );
}
