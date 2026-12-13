// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Fact, FactList, Select, TextField } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { SettingsSection } from '../../ui/page/settings';
import { ErrorText } from '../../ui/ErrorText';
import { useSignOnProviders } from '../identity/signon';
import { type Group, useGroupClaim } from './queries';

/**
 * Which sign-on provider's group claim sets the group's members (ADR
 * 0022), for an admin: at each sign-in through it, the person joins when
 * the claim names the group and leaves otherwise. A group SCIM manages
 * takes none; no provider clears it.
 */
export function GroupClaim({ group }: { group: Group }) {
  const { t } = useTranslation();
  const providers = useSignOnProviders().data ?? [];
  const claim = useGroupClaim(group.id);
  const [providerId, setProviderId] = useState(group.claim?.providerId ?? '');
  const [value, setValue] = useState(group.claim?.claim ?? '');
  return (
    <SettingsSection
      title={t('groups.claim.title')}
      facts={
        <FactList layout="stacked">
          <Fact label={t('groups.claim.provider')}>
            {group.claim ? group.claim.providerName : t('groups.claim.none')}
          </Fact>
          {group.claim && (
            <Fact label={t('groups.claim.value')} mono>
              {group.claim.claim}
            </Fact>
          )}
        </FactList>
      }
      onEdit={() => {
        setProviderId(group.claim?.providerId ?? '');
        setValue(group.claim?.claim ?? '');
        claim.reset();
      }}
      onSave={(done) => {
        claim.mutate(providerId === '' ? undefined : { providerId, claim: value }, {
          onSuccess: done,
        });
      }}
      saving={claim.isPending}
    >
      <Select
        id={`group-claim-provider-${group.id}`}
        label={t('groups.claim.provider')}
        value={providerId}
        onChange={(event) => {
          setProviderId(event.target.value);
        }}
      >
        <option value="">{t('groups.claim.none')}</option>
        {providers.map((p) => (
          <option key={p.id} value={p.id}>
            {p.name}
          </option>
        ))}
      </Select>
      {providerId !== '' && (
        <TextField
          id={`group-claim-value-${group.id}`}
          label={t('groups.claim.value')}
          hint={t('groups.claim.valueHint')}
          value={value}
          onChange={(event) => {
            setValue(event.target.value);
          }}
          required
          maxLength={255}
          autoComplete="off"
          spellCheck={false}
        />
      )}
      <ErrorText error={claim.error} conflict={t('groups.claim.taken')} />
    </SettingsSection>
  );
}
