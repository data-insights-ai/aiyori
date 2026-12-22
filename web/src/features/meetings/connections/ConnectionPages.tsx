// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, toast } from '@data-insights-ai/ui';
import { getRouteApi, useNavigate } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import { SignInCallbackPage } from '../../../app/signInCallback';
import { usePlaceName } from '../../chat';
import { useConnectGoogle, useGoogleAccounts } from '../../google';
import { ErrorText } from '../../../ui/ErrorText';
import { callTools } from '../meetingQueries';
import { useCreateMeetingCall } from './callQueries';
import { connectPath } from './connectSearch';

const route = getRouteApi('/signed-in/meetings/connect');

/** /meetings/connect: connects the person's Google account
 * (Settings → Connectors), then creates the call the link names, on a
 * press of the button, never on opening the link. Anyone can build such
 * a link, so the page names the conversation and the title the call is
 * posted with before the press. */
export function ConnectPage() {
  const { t } = useTranslation();
  const search = route.useSearch();
  const placeName = usePlaceName();
  const connected = useGoogleAccounts().length > 0;
  const name = t(`meetings.tool.tools.${search.tool ?? callTools[0] ?? 'google'}`);
  const call =
    search.channel === undefined
      ? undefined
      : {
          channelId: search.channel,
          ...(search.title === undefined ? {} : { title: search.title }),
          ...(search.thread === undefined ? {} : { threadRootId: search.thread }),
        };
  return (
    <SignInCallbackPage
      title={t(connected ? 'meetings.connection.done' : 'meetings.connection.connect', { name })}
      finishing=""
      pending={false}
    >
      <p>
        {t(
          connected
            ? 'meetings.connection.connectedThenCall'
            : call
              ? 'meetings.connection.connectThenCall'
              : 'meetings.connection.connectBody',
          { name },
        )}
      </p>
      {call && (
        <p>
          {t(
            call.title === undefined
              ? 'meetings.connection.callIn'
              : 'meetings.connection.callTitledIn',
            { place: placeName(call.channelId, call.threadRootId), title: call.title },
          )}
        </p>
      )}
      {connected && call ? (
        <StartCall call={call} name={name} />
      ) : (
        !connected && (
          <Connect name={name} returnTo={call ? connectPath(search) : '/settings/connectors'} />
        )
      )}
    </SignInCallbackPage>
  );
}

/** Leaves for Google to connect an account, for calls alone; it comes
 * back to returnTo. */
function Connect({ name, returnTo }: { name: string; returnTo: string }) {
  const { t } = useTranslation();
  const google = useConnectGoogle();
  return (
    <>
      <ErrorText error={google.error} />
      <div>
        <Button
          variant="primary"
          loading={google.isPending}
          disabled={!google.ready}
          onClick={() => {
            google.connect([], { returnTo });
          }}
        >
          {t('meetings.connection.connect', { name })}
        </Button>
      </div>
    </>
  );
}

/** Starts the call the link names and goes to its conversation, with
 * joining it as the toast's action. */
function StartCall({
  call,
  name,
}: {
  call: { channelId: string; title?: string; threadRootId?: string };
  name: string;
}) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const create = useCreateMeetingCall(call.channelId);
  const { channelId, ...body } = call;
  return (
    <>
      <ErrorText error={create.error} />
      <div>
        <Button
          variant="primary"
          loading={create.isPending}
          onClick={() => {
            create
              .mutateAsync(body, {
                onSuccess: () => {
                  void navigate({
                    to: '/channels/$channelId',
                    params: { channelId },
                    replace: true,
                  });
                },
              })
              .then(
                // The call runs also when the person left meanwhile, so the
                // way into it shows wherever they are.
                (made) => {
                  // The link comes from the meeting tool; only an https: one opens.
                  const join = URL.parse(made.joinUrl);
                  toast({
                    title: t('meetings.call.started'),
                    ...(join?.protocol === 'https:' && {
                      action: {
                        label: t('meetings.call.join', { name }),
                        onClick: () => window.open(join.href, '_blank', 'noopener,noreferrer'),
                      },
                    }),
                  });
                },
                () => undefined, // shown from create.error
              );
          }}
        >
          {t('meetings.connection.startCall')}
        </Button>
      </div>
    </>
  );
}
