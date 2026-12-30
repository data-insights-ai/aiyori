// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Loading,
  Notice,
  NoticeAction,
  NoticeText,
  NoticeTitle,
} from '@data-insights-ai/ui';
import { useQueryClient } from '@tanstack/react-query';
import { Navigate, useNavigate } from '@tanstack/react-router';
import { type ReactNode, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { loadTexts, textsLoaded } from '../../../i18n/i18n';
import { ErrorText } from '../../../ui/ErrorText';
import { clearShellCaches } from '../../../worker/register';
import { showOpen } from '../../../worker/rules';
import { forgetAccount, useAgreeWithTabs, useMe } from '..';
import { forgetAfterSignIn, rememberAfterSignIn } from '../afterSignIn';
import { forgetEntriesOf, forgetPersonalStorage } from './personalStorage';

type User = components['schemas']['User'];

/** Renders its page for the signed-in person; sends anyone else to sign
 * in, and forgets the account then, as signing out does (the app worker's
 * caches, the number on the installed app's icon, the person's entries in
 * localStorage, every query, realtime): a session that ended or was ended
 * elsewhere leaves nothing behind either.
 * Started without a connection, the query waits for one, and the page
 * shows `offline` meanwhile, which needs only the texts sign-in loaded.
 * The rest of the texts load meanwhile; the pages show once they are
 * there. A failed load offers to try again, as the page that could not
 * start does (bootFailure.ts): by loading the page again, as a browser
 * may keep a failed import's failure. */
export function RequireSignedIn({
  children,
  offline,
}: {
  children: (me: User) => ReactNode;
  offline: ReactNode;
}) {
  const { t } = useTranslation();
  const me = useMe();
  const queryClient = useQueryClient();
  const signedOut = me.data === null;
  const texts = useSignedInTexts();
  useEffect(() => {
    if (!signedOut) return;
    void clearShellCaches().catch(() => undefined);
    void showOpen(0);
    forgetPersonalStorage();
    void forgetAccount(queryClient, true);
  }, [signedOut, queryClient]);
  const { switched, last } = useSwitched(me.data?.id);
  const known = me.data?.id !== undefined;
  useEffect(() => {
    if (known) forgetAfterSignIn();
  }, [known]);
  if (switched) return <Loading label={t('ui.loading')} shape="app" />;
  if (me.isPending && me.fetchStatus === 'paused') return offline;
  if (me.isPending) return <Loading label={t('ui.loading')} shape="app" />;
  // Who is signed in could not be asked: offline it waits (above); a
  // server away says so with its Try again, and asks again by itself once
  // the connection is back (status.ts). Only when nobody is known yet: a
  // failed refetch of the person already shown (realtime's resync, a
  // return to the tab while realtime was down) leaves the app as it is,
  // instead of putting the error in its whole place.
  if (me.isError && me.data === undefined) return <ErrorText error={me.error} />;
  if (!me.data) return <ToSignIn last={last} />;
  if (texts === 'failed')
    return (
      <Notice tone="danger">
        <NoticeText>
          <NoticeTitle>{t('ui.error.unknown')}</NoticeTitle>
        </NoticeText>
        <NoticeAction>
          <Button
            variant="secondary"
            onClick={() => {
              location.reload();
            }}
          >
            {t('ui.retry')}
          </Button>
        </NoticeAction>
      </Notice>
    );
  if (texts === 'loading') return <Loading label={t('ui.loading')} shape="app" />;
  return children(me.data);
}

/** Goes to sign in, and keeps the page asked for until then: the one it
 * was first shown on, as the address changes before the sign-in page has
 * loaded. `last` is who was signed in on it. */
function ToSignIn({ last }: { last: string | undefined }) {
  const [asked] = useState(() => window.location.pathname + window.location.search);
  useEffect(() => {
    rememberAfterSignIn(asked, last);
  }, [asked, last]);
  return <Navigate to="/sign-in" />;
}

/** Loads the signed-in texts; the sign-in page needs none of them, so a
 * redirect there does not wait for them. */
function useSignedInTexts(): 'loading' | 'ready' | 'failed' {
  const [state, setState] = useState<'loading' | 'ready' | 'failed'>(() =>
    textsLoaded('signedIn') ? 'ready' : 'loading',
  );
  useEffect(() => {
    if (state !== 'loading') return;
    let current = true;
    loadTexts('signedIn').then(
      () => {
        if (current) setState('ready');
      },
      () => {
        if (current) setState('failed');
      },
    );
    return () => {
      current = false;
    };
  }, [state]);
  return state;
}

/** Whether another person is signed in than the page showed `last`, until
 * the account is forgotten and the page is home: the address was the last
 * one's. */
function useSwitched(account: string | undefined) {
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  // A session that died quietly in this tab while another tab signed in as
  // someone else: the next refetch of me is that person, with this tab's
  // cache still the first one's. Nothing renders for them until it is gone.
  const [shown, setShown] = useState(account);
  const switched = shown !== undefined && account !== undefined && shown !== account;
  // While it is asked anew (useAgreeWithTabs), the one shown last stays known.
  if (!switched && account !== undefined && shown !== account) setShown(account);
  useAgreeWithTabs(account);
  useEffect(() => {
    if (!switched) return;
    let current = true;
    forgetEntriesOf(shown);
    void forgetAccount(queryClient, true)
      .then(() => navigate({ to: '/', replace: true }))
      .then(() => {
        if (current) setShown(account);
      });
    return () => {
      current = false;
    };
  }, [switched, shown, account, queryClient, navigate]);
  return { switched, last: shown };
}
