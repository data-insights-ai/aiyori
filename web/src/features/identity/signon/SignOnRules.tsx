// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Checkbox, ConfirmDialog, Fact, FactList, Stack } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { SettingsSection } from '../../../ui/page/settings';
import { useUserPages } from '..';
import { ErrorText } from '../../../ui/ErrorText';
import {
  type SignOnRules,
  useEmergencyAccounts,
  useSetEmergencyAccounts,
  useSsoOnlyEffect,
  useUpdateRules,
} from './signOnQueries';

/** Most emergency accounts the server takes (setEmergencyAccounts). */
const maxEmergency = 2;

/** The rules of single sign-on: whether only guests and the emergency
 * accounts sign in with a passkey, and who the emergency accounts are. */
export function SignOnRulesSections({ rules }: { rules: SignOnRules }) {
  return (
    <Stack gap={24}>
      <RulesSection rules={rules} />
      <EmergencySection />
    </Stack>
  );
}

/** "SSO only", which turns on only after a confirmation naming what it
 * ends. */
function RulesSection({ rules }: { rules: SignOnRules }) {
  const { t } = useTranslation();
  const id = useId();
  const update = useUpdateRules();
  const [ssoOnly, setSsoOnly] = useState(rules.ssoOnly);
  const [confirming, setConfirming] = useState<(() => void) | undefined>();
  const effect = useSsoOnlyEffect(confirming !== undefined);
  const body = effect.data
    ? [
        t('identity.signOn.rules.confirmBody'),
        t('identity.signOn.rules.effectSessions', { count: effect.data.sessions }),
        t('identity.signOn.rules.effectPasskeys', { count: effect.data.passkeys }),
        t('identity.signOn.rules.effectInvitations', { count: effect.data.invitations }),
        t('identity.signOn.rules.effectUnlinked', { count: effect.data.unlinkedMembers }),
      ].join(' ')
    : t('identity.signOn.rules.effectCounting');
  const save = (done: () => void) => {
    update.mutate({ ssoOnly }, { onSuccess: done });
  };
  return (
    <SettingsSection
      title={t('identity.signOn.rules.title')}
      saveLabel={t('identity.signOn.rules.save')}
      facts={
        <FactList layout="stacked">
          <Fact label={t('identity.signOn.rules.ssoOnly')}>
            {t(rules.ssoOnly ? 'chat.settings.yes' : 'chat.settings.no')}
          </Fact>
        </FactList>
      }
      onEdit={() => {
        setSsoOnly(rules.ssoOnly);
        update.reset();
      }}
      onSave={(done) => {
        if (ssoOnly && !rules.ssoOnly) setConfirming(() => done);
        else save(done);
      }}
      saving={update.isPending}
    >
      <Checkbox
        id={`${id}-sso-only`}
        label={t('identity.signOn.rules.ssoOnly')}
        description={t('identity.signOn.rules.ssoOnlyHint')}
        checked={ssoOnly}
        onChange={(event) => {
          setSsoOnly(event.target.checked);
        }}
      />
      <ErrorText
        error={update.error ?? effect.error}
        conflict={t('identity.signOn.rules.noEmergency')}
      />
      <ConfirmDialog
        open={confirming !== undefined}
        tone="danger"
        title={t('identity.signOn.rules.confirmTitle')}
        body={body}
        confirmLabel={t('identity.signOn.rules.confirm')}
        cancelLabel={t('identity.signOn.rules.cancel')}
        busy={update.isPending || !effect.data}
        onConfirm={() => {
          if (confirming) save(confirming);
          setConfirming(undefined);
        }}
        onClose={() => {
          setConfirming(undefined);
        }}
      />
    </SettingsSection>
  );
}

/** The one or two admins who keep their passkeys under "SSO only",
 * chosen among the admins. */
function EmergencySection() {
  const { t } = useTranslation();
  const id = useId();
  const listed = useEmergencyAccounts();
  const admins = useUserPages('', 'person', 100, 'admin');
  const set = useSetEmergencyAccounts();
  const [chosen, setChosen] = useState<string[]>([]);
  const people = admins.data?.pages.flatMap((page) => page.items) ?? [];
  const names = (listed.data ?? []).map(
    (userId) => people.find((u) => u.id === userId)?.displayName ?? userId,
  );
  return (
    <SettingsSection
      title={t('identity.signOn.emergency.title')}
      saveLabel={t('identity.signOn.emergency.save')}
      facts={
        <Stack gap={12}>
          <p>{t('identity.signOn.emergency.intro')}</p>
          <ErrorText error={listed.error ?? admins.error} />
          <FactList layout="stacked">
            <Fact label={t('identity.signOn.emergency.title')}>
              {names.join(', ') || t('identity.signOn.emergency.none')}
            </Fact>
          </FactList>
        </Stack>
      }
      onEdit={() => {
        setChosen(listed.data ?? []);
        set.reset();
      }}
      onSave={(done) => {
        set.mutate(chosen, { onSuccess: done });
      }}
      saving={set.isPending}
    >
      <p id={`${id}-pick`}>{t('identity.signOn.emergency.pick')}</p>
      <div role="group" aria-labelledby={`${id}-pick`}>
        <Stack gap={8}>
          {people.map((u) => {
            const on = chosen.includes(u.id);
            return (
              <Checkbox
                key={u.id}
                id={`${id}-${u.id}`}
                label={u.displayName}
                description={u.email ?? ''}
                checked={on}
                disabled={!on && chosen.length >= maxEmergency}
                onChange={(event) => {
                  setChosen(
                    event.target.checked ? [...chosen, u.id] : chosen.filter((c) => c !== u.id),
                  );
                }}
              />
            );
          })}
        </Stack>
      </div>
      <ErrorText
        error={set.error}
        invalid={t('identity.signOn.emergency.invalid')}
        conflict={t('identity.signOn.emergency.conflict')}
      />
    </SettingsSection>
  );
}
