// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Loading,
  Panel,
  RecordActions,
  RecordBody,
  RecordCard,
  RecordDetail,
  RecordStatus,
  Stack,
  StatusPill,
  TechnicalDetails,
  Toolbar,
} from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { regional } from '../../../i18n/regional';
import { browserOf } from '../../../app/platform';
import { useClock } from '../../people/preferences';
import { useRevokeSession, useSessions, useSignOut } from '..';
import { ErrorText } from '../../../ui/ErrorText';
import { useTimeZone } from '../../people';
import { zoned } from '../../../ui/when';
import { MyPasskeys } from '../passkeys';
import { SignOnLinks } from '../signon';

/** Where the person is signed in, with a way to end each session. */
export function DevicesPage() {
  const { t, i18n } = useTranslation();
  const sessions = useSessions();
  const revoke = useRevokeSession();
  const signOut = useSignOut();
  const clock = useClock();
  const timeZone = useTimeZone();
  // A session is named by its browser and system ("Chrome on macOS"); the
  // user agent it signed in with stays in its details.
  const deviceOf = (userAgent: string) => {
    if (!userAgent) return t('identity.devices.unknownDevice');
    const { browser = t('identity.devices.unknownBrowser'), system } = browserOf(userAgent);
    return system ? t('identity.devices.device', { browser, system }) : browser;
  };
  const date = new Intl.DateTimeFormat(regional(i18n.language), {
    dateStyle: 'medium',
    timeStyle: 'short',
    ...zoned(timeZone),
    ...clock,
  });

  return (
    <Stack>
      <p className="hint">{t('identity.devices.intro')}</p>
      <ErrorText error={sessions.error ?? revoke.error ?? signOut.error} />
      <Panel title={t('identity.devices.listTitle')}>
        {sessions.isPending && <Loading label={t('ui.loading')} />}
        {/* The rows are a group of their own, so the last keeps the list's edge; the stack's gap keeps "Sign out everywhere" off it. */}
        <Stack>
          <div>
            {sessions.data?.map((session) => {
              const name = deviceOf(session.userAgent);
              return (
                <RecordCard key={session.id} layout="row" title={name}>
                  <RecordDetail>
                    {t('identity.devices.lastSeen', {
                      when: date.format(new Date(session.lastSeenAt)),
                    })}
                  </RecordDetail>
                  {session.current ? (
                    <RecordStatus>
                      <StatusPill tone="ok">{t('identity.devices.current')}</StatusPill>
                    </RecordStatus>
                  ) : (
                    <RecordActions>
                      <Button
                        variant="secondary"
                        size="sm"
                        loading={revoke.isPending && revoke.variables === session.id}
                        // One button per row: its name says which device.
                        aria-label={t('identity.devices.revokeOf', {
                          name,
                        })}
                        onClick={() => {
                          revoke.mutate(session.id);
                        }}
                      >
                        {t('identity.devices.revoke')}
                      </Button>
                    </RecordActions>
                  )}
                  <UserAgentDetails id={session.id} userAgent={session.userAgent} />
                </RecordCard>
              );
            })}
          </div>
          <Toolbar align="end">
            <Button
              variant="danger"
              loading={signOut.isPending}
              onClick={() => {
                signOut.mutate({ everywhere: true });
              }}
            >
              {t('identity.devices.signOutEverywhere')}
            </Button>
          </Toolbar>
        </Stack>
      </Panel>
      <MyPasskeys />
      <SignOnLinks />
    </Stack>
  );
}

/** The user agent a session signed in with, in full, closed until asked
 * for; its name shows only the browser and system. */
function UserAgentDetails({ id, userAgent }: { id: string; userAgent: string }) {
  const { t } = useTranslation();
  if (!userAgent) return null;
  return (
    <RecordBody>
      <TechnicalDetails
        id={`session-${id}`}
        title={t('identity.devices.detailsTitle')}
        toggleLabel={t('identity.devices.details')}
        copyLabel={(label) => t('identity.devices.copyValue', { label })}
        copiedLabel={t('identity.copied')}
        failedLabel={t('ui.copyFailed')}
        values={[{ key: 'userAgent', label: t('identity.devices.userAgent'), value: userAgent }]}
      />
    </RecordBody>
  );
}
