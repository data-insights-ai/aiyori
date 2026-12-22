// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Notice, NoticeAction, NoticeText, NoticeTitle } from '@data-insights-ai/ui';
import { X } from 'lucide-react';
import { useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ProblemError } from '../../../api/problem';
import type { ComposerAction } from '../../slots';
import { ErrorText } from '../../../ui/ErrorText';
import { fetchGoogleAccounts, useConnectGoogle } from '../../google';
import { sameAccount } from '../../identity';
import { callTools, type MeetingTool } from '../meetingQueries';
import { useCreateMeetingCall } from './callQueries';
import { connectPath } from './connectSearch';

/** A call the person asked for before connecting the tool. */
interface Asked {
  tool: MeetingTool;
  title: string;
}

const conflict = (error: unknown) => error instanceof ProblemError && error.status === 409;

/** `/meet [title]` in the composer: the composer's command path runs it
 * for the built-in command, and it starts the call through
 * createMeetingCall, whose card is the message. Not connected yet (or the
 * tool refused the connection), it answers the person alone with a button
 * that connects and then starts the call. */
export const meetAction: ComposerAction = function useMeetAction(context) {
  const create = useCreateMeetingCall(context.channelId);
  const queries = useQueryClient();
  const [asked, setAsked] = useState<Asked>();
  const thread = context.threadRootId === undefined ? {} : { threadRootId: context.threadRootId };
  // The server picks the tool; asking nothing before the command runs
  // keeps every composer from loading the tools and connections.
  const meet = (args: string, done: () => void) => {
    const title = args.trim();
    // Also once the person looks elsewhere (mutate()'s own callbacks do not).
    sameAccount(create.mutateAsync({ ...(title === '' ? {} : { title }), ...thread })).then(
      () => {
        setAsked(undefined);
        done();
      },
      (error: unknown) => {
        if (!conflict(error)) return;
        // A 409 is also an archived conversation or a deleted thread:
        // only without a Google account (Settings → Connectors) is it
        // the person's to connect.
        const missing = fetchGoogleAccounts(queries).then(
          (list) => list.length === 0,
          () => true,
        );
        sameAccount(missing).then(
          (first) => {
            if (!first) return;
            setAsked({ tool: callTools[0] ?? 'google', title });
            done();
          },
          () => undefined, // signed out meanwhile
        );
      },
    );
  };
  return {
    busy: create.isPending,
    error: asked === undefined ? create.error : null,
    localCommands: { meet },
    notes: asked && (
      <ConnectFirst
        asked={asked}
        call={{ channelId: context.channelId, ...thread }}
        onDismiss={() => {
          setAsked(undefined);
        }}
      />
    ),
  };
};

/** The answer only the person sees: connect the tool, and the call
 * starts once they are back. */
function ConnectFirst({
  asked,
  call,
  onDismiss,
}: {
  asked: Asked;
  call: { channelId: string; threadRootId?: string };
  onDismiss: () => void;
}) {
  const { t } = useTranslation();
  const start = useConnectGoogle();
  const name = t(`meetings.tool.tools.${asked.tool}`);
  return (
    <div role="status">
      <Notice variant="line">
        <NoticeText>
          <NoticeTitle>{t('meetings.call.connectFirst', { name })}</NoticeTitle>
          <p>{t('meetings.connection.connectThenCall', { name })}</p>
          <ErrorText error={start.error} />
          <div>
            <Button
              variant="primary"
              size="sm"
              loading={start.isPending}
              disabled={!start.ready}
              onClick={() => {
                start.connect([], {
                  returnTo: connectPath({
                    tool: asked.tool,
                    channel: call.channelId,
                    ...(asked.title === '' ? {} : { title: asked.title }),
                    ...(call.threadRootId === undefined ? {} : { thread: call.threadRootId }),
                  }),
                });
              }}
            >
              {t('meetings.connection.connect', { name })}
            </Button>
          </div>
        </NoticeText>
        <NoticeAction>
          <Button
            variant="ghost"
            size="sm"
            iconOnly
            aria-label={t('chat.composer.dismiss')}
            title={t('chat.composer.dismiss')}
            onClick={onDismiss}
          >
            <X aria-hidden />
          </Button>
        </NoticeAction>
      </Notice>
    </div>
  );
}
