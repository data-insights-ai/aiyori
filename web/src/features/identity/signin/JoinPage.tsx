// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Notice, NoticeTitle, SignIn, TextField } from '@data-insights-ai/ui';
import { Navigate } from '@tanstack/react-router';
import { KeyRound } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { usePageTitle } from '../../../app/pageTitle';
import { ProblemError } from '../../../api/problem';
import { useJoin } from '..';
import { ErrorText } from '../../../ui/ErrorText';
import { SignOnButtons, useInviteOptions } from '../signon';

// The invitation token is in the URL fragment, so it never reaches a
// server log or a Referer header.
function tokenFromLocation(): string {
  return window.location.hash.slice(1);
}

/** The passkey's name and the button that creates it. */
function PasskeyFields({
  name,
  onName,
  join,
}: {
  name: string;
  onName: (name: string) => void;
  join: ReturnType<typeof useJoin>;
}) {
  const { t } = useTranslation();
  return (
    <>
      <TextField
        id="join-passkey"
        label={t('identity.join.passkeyName')}
        value={name}
        onChange={(event) => {
          onName(event.target.value);
        }}
        required
        maxLength={100}
      />
      <Button type="submit" size="lg" loading={join.isPending}>
        <KeyRound aria-hidden />
        {t('identity.join.action')}
      </Button>
      <ErrorText
        error={join.error}
        rejected={t('identity.error.rejected')}
        invalid={t('identity.join.invalid')}
      />
    </>
  );
}

/** Accepts an invitation the way it may be (getInviteOptions): with a
 * passkey, or through the sign-on providers that take it. Under "SSO only"
 * that is only a provider of the invited address's domain, and a passkey
 * only for a guest or an emergency account. */
export function JoinPage() {
  const { t } = useTranslation();
  const join = useJoin();
  usePageTitle(t('identity.join.title'));
  const [token] = useState(tokenFromLocation);
  const options = useInviteOptions(token);
  const [displayName, setDisplayName] = useState('');
  const [passkeyName, setPasskeyName] = useState(() => t('identity.join.passkeyNameDefault'));
  const passkey = options.data?.passkey === true;

  if (join.isSuccess) return <Navigate to="/" />;
  return (
    <SignIn
      kicker={t('app.name')}
      eyebrow={t('identity.join.eyebrow')}
      title={t('identity.join.title')}
      lede={t(passkey || !options.data ? 'identity.join.intro' : 'identity.join.introSignOn')}
      restriction={t('identity.join.restriction')}
      foot={[t('identity.signIn.footPasskeys'), t('identity.signIn.footNoPassword')]}
      onSubmit={(event) => {
        event.preventDefault();
        if (passkey) join.mutate({ token, displayName, passkeyName });
      }}
    >
      {!token ? (
        <Notice variant="line" tone="danger">
          <NoticeTitle>{t('identity.join.noToken')}</NoticeTitle>
        </Notice>
      ) : options.error instanceof ProblemError && options.error.status === 400 ? (
        <Notice variant="line" tone="danger">
          <NoticeTitle>{t('identity.signOn.result.invite')}</NoticeTitle>
        </Notice>
      ) : options.isError ? (
        <ErrorText error={options.error} />
      ) : options.data && !passkey && options.data.providers.length === 0 ? (
        <Notice variant="line" tone="danger">
          <NoticeTitle>{t('identity.join.noWay')}</NoticeTitle>
        </Notice>
      ) : (
        options.data && (
          <>
            <TextField
              id="join-name"
              label={t('identity.join.displayName')}
              hint={t('identity.join.displayNameHint')}
              value={displayName}
              onChange={(event) => {
                setDisplayName(event.target.value);
              }}
              autoComplete="name"
              maxLength={100}
            />
            {passkey && <PasskeyFields name={passkeyName} onName={setPasskeyName} join={join} />}
            <SignOnButtons
              offered={options.data.providers}
              start={
                displayName.trim()
                  ? { inviteToken: token, displayName: displayName.trim() }
                  : { inviteToken: token }
              }
            />
          </>
        )
      )}
    </SignIn>
  );
}
