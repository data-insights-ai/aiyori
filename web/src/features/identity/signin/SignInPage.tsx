// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, SignIn } from '@data-insights-ai/ui';
import { Navigate } from '@tanstack/react-router';
import { KeyRound } from 'lucide-react';
import { useEffect } from 'react';
import { useTranslation } from 'react-i18next';

import { usePageTitle } from '../../../app/pageTitle';
import { afterSignIn } from '../afterSignIn';
import { DemoVisit } from './DemoVisit';
import { useMe, useSignIn } from '..';
import { ErrorText } from '../../../ui/ErrorText';
import { SignOnButtons, SignOnResult, useSignOnOptions } from '../signon';
import { useWorkspace } from '../../workspace';
import { WorkspaceLogo } from '../../workspace/settings';
import './signin.css';

export function SignInPage() {
  const { t } = useTranslation();
  const me = useMe();
  const signIn = useSignIn();
  usePageTitle(t('identity.signIn.title'));
  const workspace = useWorkspace().data;
  // SSO only: the passkey button stays, for admins.
  const ssoOnly = useSignOnOptions().data?.ssoOnly ?? false;

  const next = me.data ? afterSignIn(me.data.id) : undefined;
  const withQuery = next?.includes('?') === true;
  useEffect(() => {
    // The authorization endpoint's query reaches it as it came: the
    // router would parse and write it again, changing values like state.
    if (next && withQuery) window.location.replace(next);
  }, [next, withQuery]);
  if (next && !withQuery) return <Navigate to={next} />;
  if (next) return null;
  return (
    <SignIn
      kicker={workspace?.name ?? t('app.name')}
      eyebrow={t('identity.signIn.eyebrow')}
      title={t('identity.signIn.title')}
      lede={t('identity.signIn.intro')}
      restriction={t('identity.signIn.noAccount')}
      foot={[t('identity.signIn.footPasskeys'), t('identity.signIn.footNoPassword')]}
      onSubmit={(event) => {
        event.preventDefault();
        signIn.mutate();
      }}
    >
      <WorkspaceLogo workspace={workspace} className="workspace-logo-large" />
      <SignOnResult />
      <DemoVisit />
      {/* A provider sends the browser back here, which goes on to the
          page that was asked for. */}
      <SignOnButtons start={afterSignIn() === '/' ? {} : { redirectTo: '/sign-in' }} />
      <Button
        type="submit"
        size="lg"
        variant={ssoOnly ? 'secondary' : 'primary'}
        loading={signIn.isPending}
      >
        <KeyRound aria-hidden />
        {t(ssoOnly ? 'identity.signIn.actionEmergency' : 'identity.signIn.action')}
      </Button>
      <ErrorText error={signIn.error} rejected={t('identity.error.passkeyRejected')} />
    </SignIn>
  );
}
